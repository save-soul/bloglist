// Package crawler 并发抓取各博客的 RSS/Atom：带 If-None-Match / If-Modified-Since 条件请求、
// 分级抓取频率与失败退避，把文章写入 posts 表并维护抓取状态。
package crawler

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"bloglist/internal/feed"
	"bloglist/internal/model"
	"bloglist/internal/store"
)

const (
	UserAgent = "Mozilla/5.0 (compatible; BlogListBot/0.1; personal blog directory; conditional requests)"
	maxBody   = 8 << 20
	maxItems  = 60
)

// Options 控制一次抓取运行。
type Options struct {
	Concurrency   int
	Timeout       time.Duration
	Limit         int  // 本次最多抓取多少个到期博客，0 表示不限
	IncludeDead   bool // 是否也抓取上游标记为疑似失效的博客
	Only          string
	ProgressEvery int
	Now           func() time.Time
}

// Report 汇总一次抓取的结果。
type Report struct {
	Due         int
	OK          int
	NotModified int
	Failed      int
	NewPosts    int
	Failures    []string
	Duration    time.Duration
}

type kind int

const (
	kindOK kind = iota
	kindNotModified
	kindFail
)

type result struct {
	kind     kind
	inserted int
	errText  string
}

// Run 抓取所有到期的博客，直到完成或 ctx 被取消。
func Run(ctx context.Context, s *store.Store, opts Options) (rep Report, err error) {
	if opts.Concurrency <= 0 {
		opts.Concurrency = 8
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 12 * time.Second
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	start := time.Now()
	defer func() { rep.Duration = time.Since(start) }()

	targets, err := s.DueCrawlTargets(nowFn().UTC().Format(time.RFC3339), opts.IncludeDead, opts.Limit, opts.Only)
	if err != nil {
		return rep, err
	}
	rep.Due = len(targets)
	if len(targets) == 0 {
		return rep, nil
	}

	client := &http.Client{
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			MaxIdleConns:          128,
			MaxIdleConnsPerHost:   4,
			IdleConnTimeout:       60 * time.Second,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: opts.Timeout,
		},
	}

	jobs := make(chan model.CrawlTarget)
	var mu sync.Mutex
	var wg sync.WaitGroup
	var done atomic.Int64
	every := opts.ProgressEvery
	if every <= 0 {
		every = 100
	}

	for i := 0; i < opts.Concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for t := range jobs {
				res := crawlOne(ctx, client, s, t, opts.Timeout, nowFn)
				mu.Lock()
				switch res.kind {
				case kindOK:
					rep.OK++
					rep.NewPosts += res.inserted
				case kindNotModified:
					rep.NotModified++
				default:
					rep.Failed++
					if len(rep.Failures) < 10 {
						rep.Failures = append(rep.Failures, fmt.Sprintf("%s: %s", t.URLKey, res.errText))
					}
				}
				mu.Unlock()
				n := done.Add(1)
				if int(n)%every == 0 || int(n) == len(targets) {
					mu.Lock()
					fmt.Printf("  进度 %d/%d · 成功 %d · 304 %d · 失败 %d · 新文章 %d\n", n, len(targets), rep.OK, rep.NotModified, rep.Failed, rep.NewPosts)
					mu.Unlock()
				}
			}
		}()
	}

	for _, t := range targets {
		select {
		case jobs <- t:
		case <-ctx.Done():
			close(jobs)
			wg.Wait()
			return rep, ctx.Err()
		}
	}
	close(jobs)
	wg.Wait()
	return rep, nil
}

func crawlOne(parent context.Context, client *http.Client, s *store.Store, t model.CrawlTarget, timeout time.Duration, nowFn func() time.Time) result {
	now := nowFn().UTC()
	nowStr := now.Format(time.RFC3339)
	fail := func(msg string) result {
		return recordFailure(s, t, now, nowStr, msg)
	}

	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, t.FeedURL, nil)
	if err != nil {
		return fail("RSS 地址无效")
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept", "application/rss+xml, application/atom+xml, application/xml;q=0.9, text/xml;q=0.8, */*;q=0.5")
	if t.ETag != "" {
		req.Header.Set("If-None-Match", t.ETag)
	}
	if t.LastModified != "" {
		req.Header.Set("If-Modified-Since", t.LastModified)
	}

	resp, err := client.Do(req)
	if err != nil {
		return fail(describeErr(err))
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusNotModified:
		latest, _ := s.LatestPostTime(t.ID)
		next := now.Add(nextInterval(latest, now)).Format(time.RFC3339)
		if _, err := s.SaveCrawlSuccess(t.ID, nowStr, t.ETag, t.LastModified, next, nil); err != nil {
			return fail("写入数据库失败")
		}
		return result{kind: kindNotModified}

	case http.StatusOK:
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
		if err != nil {
			return fail("读取响应失败")
		}
		if len(body) > maxBody {
			return fail("响应超过 8MB")
		}
		items, err := feed.Parse(body)
		if err != nil {
			return fail(err.Error())
		}
		posts, latest := toPosts(t, items, now)
		next := now.Add(nextInterval(latest, now)).Format(time.RFC3339)
		etag := strings.TrimSpace(resp.Header.Get("ETag"))
		lastMod := strings.TrimSpace(resp.Header.Get("Last-Modified"))
		inserted, err := s.SaveCrawlSuccess(t.ID, nowStr, etag, lastMod, next, posts)
		if err != nil {
			return fail("写入数据库失败")
		}
		return result{kind: kindOK, inserted: inserted}

	default:
		return fail(fmt.Sprintf("HTTP %d", resp.StatusCode))
	}
}

func recordFailure(s *store.Store, t model.CrawlTarget, now time.Time, nowStr, msg string) result {
	msg = truncate(cleanErr(msg), 180)
	failCount := t.FailCount + 1
	next := now.Add(failureBackoff(failCount)).Format(time.RFC3339)
	since := t.FailSince
	if since == "" {
		since = nowStr
	}
	_ = s.SaveCrawlFailure(t.ID, nowStr, msg, since, next)
	return result{kind: kindFail, errText: msg}
}

// nextInterval 按最近一篇文章的发布时间决定下次抓取间隔：30 天内 1 小时、一年内 4 小时、其余 24 小时。
func nextInterval(latest, now time.Time) time.Duration {
	if latest.IsZero() {
		return 24 * time.Hour
	}
	age := now.Sub(latest)
	if age < 0 {
		age = 0
	}
	switch {
	case age < 30*24*time.Hour:
		return time.Hour
	case age < 365*24*time.Hour:
		return 4 * time.Hour
	default:
		return 24 * time.Hour
	}
}

// failureBackoff 连续失败后的退避：15 分钟起逐次翻倍，封顶 24 小时。
func failureBackoff(failCount int) time.Duration {
	if failCount < 1 {
		failCount = 1
	}
	shift := failCount - 1
	if shift > 6 {
		shift = 6
	}
	d := 15 * time.Minute * time.Duration(1<<shift)
	if d > 24*time.Hour {
		d = 24 * time.Hour
	}
	return d
}

func toPosts(t model.CrawlTarget, items []feed.Item, now time.Time) ([]model.Post, time.Time) {
	base, err := url.Parse(t.FeedURL)
	if err != nil {
		base = nil
	}
	nowStr := now.UTC().Format(time.RFC3339)
	seen := map[string]bool{}
	posts := make([]model.Post, 0, len(items))
	var latest time.Time

	for i, it := range items {
		if i >= maxItems {
			break
		}
		link := resolve(base, it.Link)
		if !isHTTP(link) {
			if g := strings.TrimSpace(it.GUID); isHTTP(g) {
				link = g
			} else {
				continue
			}
		}
		keySrc := strings.ToLower(strings.TrimSpace(it.GUID))
		if keySrc == "" {
			keySrc = strings.ToLower(link)
		}
		sum := sha1.Sum([]byte(keySrc))
		key := hex.EncodeToString(sum[:8])
		if seen[key] {
			continue
		}
		seen[key] = true
		title := strings.TrimSpace(it.Title)
		if title == "" {
			title = link
		}
		published := ""
		if !it.Published.IsZero() && it.Published.Year() >= 1995 {
			pu := it.Published.UTC()
			published = pu.Format(time.RFC3339)
			if pu.After(latest) {
				latest = pu
			}
		}
		posts = append(posts, model.Post{
			BlogID:      t.ID,
			URLKey:      key,
			Title:       title,
			URL:         link,
			PublishedAt: published,
			FetchedAt:   nowStr,
		})
	}
	return posts, latest
}

func resolve(base *url.URL, ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	u, err := url.Parse(ref)
	if err != nil {
		return ""
	}
	if u.IsAbs() {
		u.Scheme = strings.ToLower(u.Scheme)
		return u.String()
	}
	if base == nil || base.Scheme == "" {
		return ref
	}
	return base.ResolveReference(u).String()
}

func isHTTP(s string) bool {
	l := strings.ToLower(s)
	return strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://")
}

func describeErr(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "请求超时"
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return "请求超时"
	}
	var ue *url.Error
	if errors.As(err, &ue) && ue.Err != nil {
		err = ue.Err
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "no such host"):
		return "域名无法解析"
	case strings.Contains(msg, "certificate"):
		return "证书错误"
	case strings.Contains(msg, "connection refused"):
		return "连接被拒绝"
	case strings.Contains(msg, "connection reset"):
		return "连接被重置"
	case strings.Contains(msg, "eof"):
		return "连接中断"
	case strings.Contains(msg, "socks") || strings.Contains(msg, "proxy"):
		return "代理连接失败"
	}
	return cleanErr(err.Error())
}

func cleanErr(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	s = strings.ReplaceAll(s, "Get \"", "")
	return s
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
