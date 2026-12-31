// Package export 把 SQLite 中的博客与文章导出为站点可消费的静态文件：
// site/src/data/blogs.json、posts.json、posts/shard-*.json、blogPosts.json，以及 site/public/feed.opml 与 feed.xml。
package export

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"bloglist/internal/model"
	"bloglist/internal/store"
	"bloglist/internal/upstream"
)

const (
	UpstreamRepo = "https://github.com/timqian/chinese-independent-blogs"
	// 站点自身的名称与地址，需与 site/src/consts.ts 保持一致（用于 feed.xml 与回复文案）。
	SiteURL     = "https://sameway.org"
	SiteName    = "同路 SameWay"
	SiteTagline = "写博客的人，都在同一条路上。"
	// 时间线全量导出到 posts/shard-XXXX.json，每片 postShardSize 篇，供站点静态分页。
	postShardSize = 500
	maxPerBlog    = 8
	maxFeed       = 100
)

type siteBlog struct {
	ID           int64    `json:"id"`
	Slug         string   `json:"slug"`
	Name         string   `json:"name"`
	URL          string   `json:"url"`
	Host         string   `json:"host"`
	Feed         string   `json:"feed,omitempty"`
	Tags         []string `json:"tags"`
	Status       string   `json:"status"`
	Featured     bool     `json:"featured,omitempty"`
	FailReason   string   `json:"failReason,omitempty"`
	Source       string   `json:"source"`
	FirstSeen    string   `json:"firstSeen"`
	LastOkAt     string   `json:"lastOkAt,omitempty"`
	LatestPostAt string   `json:"latestPostAt,omitempty"`
	CrawlError   string   `json:"crawlError,omitempty"`
}

type postBrief struct {
	Title       string `json:"title"`
	URL         string `json:"url"`
	PublishedAt string `json:"publishedAt"`
}

type latestPost struct {
	BlogSlug    string `json:"blogSlug"`
	Blog        string `json:"blog"`
	Title       string `json:"title"`
	URL         string `json:"url"`
	PublishedAt string `json:"publishedAt"`
	FetchedAt   string `json:"fetchedAt"`
	Date        string `json:"date"`
}

// Report 是导出结果的简要统计。
type Report struct {
	Blogs        int
	Active       int
	Dead         int
	Other        int
	Feed         int
	Tags         int
	OPML         int
	Posts        int
	CrawledBlogs int
	Timeline     int
	PostShards   int
	Featured     int
	FeedItems    int
}

// Export 生成站点数据文件。
func Export(s *store.Store, siteDir, generatedAt string) (Report, error) {
	var rep Report
	blogs, err := s.ListBlogs()
	if err != nil {
		return rep, err
	}
	posts, err := s.AllPosts()
	if err != nil {
		return rep, err
	}
	now, _ := time.Parse(time.RFC3339, generatedAt)
	if now.IsZero() {
		now = time.Now().UTC()
	}

	usedSlugs := map[string]bool{}
	items := make([]siteBlog, 0, len(blogs))
	indexByID := map[int64]int{}
	tagSet := map[string]struct{}{}

	for _, b := range blogs {
		if b.Hidden {
			continue
		}
		name := b.Name
		if v := strings.TrimSpace(b.OverrideName); v != "" {
			name = v
		}
		tagsRaw := b.TagsRaw
		if v := strings.TrimSpace(b.OverrideTags); v != "" {
			tagsRaw = v
		}
		tags := upstream.SplitTags(tagsRaw)
		if tags == nil {
			tags = []string{}
		}
		for _, t := range tags {
			tagSet[strings.ToLower(t)] = struct{}{}
		}

		status := "unknown"
		switch b.UpstreamState {
		case model.StateActive:
			status = "active"
		case model.StateDead:
			status = "dead"
		case model.StateRemoved:
			status = "removed"
		default:
			// 本地收录且上游尚未列出：视为活跃，进入默认列表与 OPML。
			if b.Source == model.SourceLocal {
				status = "active"
			}
		}

		host := b.URLKey
		if h := hostOf(b.URL); h != "" {
			host = h
		}
		slug := uniqueSlug(slugify(b.URLKey), b.ID, usedSlugs)
		usedSlugs[slug] = true

		feed := strings.TrimSpace(b.FeedURL)
		if v := strings.TrimSpace(b.OverrideFeed); v != "" {
			feed = v
		}
		if feed != "" {
			rep.Feed++
		}
		switch status {
		case "active":
			rep.Active++
		case "dead":
			rep.Dead++
		default:
			rep.Other++
		}
		if strings.TrimSpace(b.LastOkAt) != "" {
			rep.CrawledBlogs++
		}
		if b.Featured {
			rep.Featured++
		}
		indexByID[b.ID] = len(items)
		items = append(items, siteBlog{
			ID:         b.ID,
			Slug:       slug,
			Name:       name,
			URL:        strings.TrimSpace(b.URL),
			Host:       host,
			Feed:       feed,
			Tags:       tags,
			Status:     status,
			Featured:   b.Featured,
			FailReason: strings.TrimSpace(b.FailReason),
			Source:     b.Source,
			FirstSeen:  b.FirstSeen,
			LastOkAt:   strings.TrimSpace(b.LastOkAt),
			CrawlError: strings.TrimSpace(b.CrawlError),
		})
	}
	rep.Blogs = len(items)
	rep.Tags = len(tagSet)
	rep.Posts = len(posts)

	// 文章按有效时间倒序：优先发布时间（拒绝明显超前于当前时间的异常值），否则用抓取时间。
	eff := make([]time.Time, len(posts))
	for i, p := range posts {
		eff[i] = effectiveTime(p, now)
	}
	order := make([]int, len(posts))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		ta, tb := eff[order[a]], eff[order[b]]
		if !ta.Equal(tb) {
			return ta.After(tb)
		}
		return posts[order[a]].BlogID < posts[order[b]].BlogID
	})

	timeline := make([]latestPost, 0, len(posts))
	byBlog := map[string][]postBrief{}
	latestByBlog := map[int64]time.Time{}
	for _, idx := range order {
		p := posts[idx]
		pos, ok := indexByID[p.BlogID]
		if !ok {
			continue // 隐藏的博客不导出文章
		}
		b := items[pos]
		if t := eff[idx]; t.After(latestByBlog[p.BlogID]) {
			latestByBlog[p.BlogID] = t
		}
		if len(byBlog[b.Slug]) < maxPerBlog {
			byBlog[b.Slug] = append(byBlog[b.Slug], postBrief{Title: p.Title, URL: p.URL, PublishedAt: p.PublishedAt})
		}
		date := ""
		if !eff[idx].IsZero() {
			date = eff[idx].UTC().Format("2006-01-02")
		}
		timeline = append(timeline, latestPost{
			BlogSlug:    b.Slug,
			Blog:        b.Name,
			Title:       p.Title,
			URL:         p.URL,
			PublishedAt: p.PublishedAt,
			FetchedAt:   p.FetchedAt,
			Date:        date,
		})
	}
	for id, t := range latestByBlog {
		if pos, ok := indexByID[id]; ok {
			items[pos].LatestPostAt = t.UTC().Format(time.RFC3339)
		}
	}
	rep.Timeline = len(timeline)

	srcDir := filepath.Join(siteDir, "src", "data")
	if err := writeBlogs(filepath.Join(srcDir, "blogs.json"), generatedAt, items); err != nil {
		return rep, err
	}
	shards, err := writePostShards(filepath.Join(srcDir, "posts"), timeline)
	if err != nil {
		return rep, err
	}
	rep.PostShards = shards
	if err := writePostsMeta(filepath.Join(srcDir, "posts.json"), generatedAt, len(posts), rep.CrawledBlogs, rep.Timeline, shards, postShardSize); err != nil {
		return rep, err
	}
	if err := writeBlogPosts(filepath.Join(srcDir, "blogPosts.json"), byBlog); err != nil {
		return rep, err
	}
	n, err := writeOPML(filepath.Join(siteDir, "public", "feed.opml"), items)
	if err != nil {
		return rep, err
	}
	rep.OPML = n
	fn, err := writeFeed(filepath.Join(siteDir, "public", "feed.xml"), generatedAt, now, items, timeline)
	if err != nil {
		return rep, err
	}
	rep.FeedItems = fn
	return rep, nil
}

func effectiveTime(p model.Post, now time.Time) time.Time {
	if p.PublishedAt != "" {
		if t, err := time.Parse(time.RFC3339, p.PublishedAt); err == nil && !t.After(now.Add(48*time.Hour)) {
			return t.UTC()
		}
	}
	if t, err := time.Parse(time.RFC3339, p.FetchedAt); err == nil {
		return t.UTC()
	}
	return time.Time{}
}

func writeBlogs(path, generatedAt string, items []siteBlog) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	var buf bytes.Buffer
	buf.WriteString("{\n")
	fmt.Fprintf(&buf, "  \"generatedAt\": %s,\n", mustJSON(generatedAt))
	fmt.Fprintf(&buf, "  \"upstream\": %s,\n", mustJSON(UpstreamRepo))
	fmt.Fprintf(&buf, "  \"license\": %s,\n", mustJSON("MIT"))
	buf.WriteString("  \"blogs\": [\n")
	for i, it := range items {
		line, err := json.Marshal(it)
		if err != nil {
			return err
		}
		buf.WriteString("    ")
		buf.Write(line)
		if i < len(items)-1 {
			buf.WriteString(",")
		}
		buf.WriteString("\n")
	}
	buf.WriteString("  ]\n}\n")
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

// writePostsMeta 写出时间线元信息；文章本身按 postShardSize 分片写在 posts/ 目录。
func writePostsMeta(path, generatedAt string, total, crawled, timeline, shards, shardSize int) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	var buf bytes.Buffer
	buf.WriteString("{\n")
	fmt.Fprintf(&buf, "  \"generatedAt\": %s,\n", mustJSON(generatedAt))
	fmt.Fprintf(&buf, "  \"totalPosts\": %d,\n", total)
	fmt.Fprintf(&buf, "  \"crawledBlogs\": %d,\n", crawled)
	fmt.Fprintf(&buf, "  \"timelinePosts\": %d,\n", timeline)
	fmt.Fprintf(&buf, "  \"shardCount\": %d,\n", shards)
	fmt.Fprintf(&buf, "  \"shardSize\": %d\n", shardSize)
	buf.WriteString("}\n")
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

// writePostShards 把时间线按顺序切成 shard-0001.json、shard-0002.json…，并清理上次导出遗留的旧分片。
func writePostShards(dir string, timeline []latestPost) (int, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, err
	}
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() && strings.HasPrefix(name, "shard-") && strings.HasSuffix(name, ".json") {
			if err := os.Remove(filepath.Join(dir, name)); err != nil {
				return 0, err
			}
		}
	}
	shards := 0
	for start := 0; start < len(timeline); start += postShardSize {
		end := start + postShardSize
		if end > len(timeline) {
			end = len(timeline)
		}
		shards++
		var buf bytes.Buffer
		buf.WriteString("[\n")
		for i, it := range timeline[start:end] {
			line, err := json.Marshal(it)
			if err != nil {
				return 0, err
			}
			buf.WriteString("  ")
			buf.Write(line)
			if i < end-start-1 {
				buf.WriteString(",")
			}
			buf.WriteString("\n")
		}
		buf.WriteString("]\n")
		name := fmt.Sprintf("shard-%04d.json", shards)
		if err := os.WriteFile(filepath.Join(dir, name), buf.Bytes(), 0o644); err != nil {
			return 0, err
		}
	}
	return shards, nil
}

func writeBlogPosts(path string, byBlog map[string][]postBrief) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(byBlog)
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

type opmlDoc struct {
	XMLName xml.Name `xml:"opml"`
	Version string   `xml:"version,attr"`
	Head    opmlHead `xml:"head"`
	Body    opmlBody `xml:"body"`
}
type opmlHead struct {
	Title       string `xml:"title"`
	DateCreated string `xml:"dateCreated"`
}
type opmlBody struct {
	Outlines []opmlOutline `xml:"outline"`
}
type opmlOutline struct {
	Text    string `xml:"text,attr"`
	Title   string `xml:"title,attr"`
	Type    string `xml:"type,attr"`
	XMLURL  string `xml:"xmlUrl,attr"`
	HTMLURL string `xml:"htmlUrl,attr"`
}

func writeOPML(path string, items []siteBlog) (int, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return 0, err
	}
	doc := opmlDoc{Version: "2.0", Head: opmlHead{Title: SiteName + " · 订阅列表"}}
	for _, it := range items {
		if it.Status != "active" || it.Feed == "" {
			continue
		}
		doc.Body.Outlines = append(doc.Body.Outlines, opmlOutline{
			Text: it.Name, Title: it.Name, Type: "rss", XMLURL: it.Feed, HTMLURL: it.URL,
		})
	}
	sort.SliceStable(doc.Body.Outlines, func(i, j int) bool {
		return doc.Body.Outlines[i].Text < doc.Body.Outlines[j].Text
	})
	out, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		return 0, err
	}
	data := append([]byte(xml.Header), out...)
	data = append(data, '\n')
	return len(doc.Body.Outlines), os.WriteFile(path, data, 0o644)
}

// Slug 返回博客域名对应的静态路径 slug（与站点 /b/<slug>/ 一致）。
func Slug(urlKey string) string { return slugify(urlKey) }

// feedPubDate 把文章发布时间转为 RFC 1123 格式（无法解析时用抓取时间兜底，仍无效则返回空串）。
func feedPubDate(p latestPost) string {
	for _, raw := range []string{p.PublishedAt, p.FetchedAt} {
		if raw == "" {
			continue
		}
		if t, err := time.Parse(time.RFC3339, raw); err == nil {
			return t.UTC().Format(time.RFC1123Z)
		}
	}
	return ""
}

type rssDoc struct {
	XMLName xml.Name   `xml:"rss"`
	Version string     `xml:"version,attr"`
	Atom    string     `xml:"xmlns:atom,attr"`
	Channel rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title         string    `xml:"title"`
	Link          string    `xml:"link"`
	Description   string    `xml:"description"`
	Language      string    `xml:"language"`
	LastBuildDate string    `xml:"lastBuildDate"`
	Generator     string    `xml:"generator"`
	AtomLink      rssAtom   `xml:"atom:link"`
	Items         []rssItem `xml:"item"`
}

type rssAtom struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
	Type string `xml:"type,attr"`
}

type rssItem struct {
	Title   string  `xml:"title"`
	Link    string  `xml:"link"`
	GUID    rssGUID `xml:"guid"`
	PubDate string  `xml:"pubDate,omitempty"`
	Source  *rssSrc `xml:"source,omitempty"`
}

type rssGUID struct {
	IsPermaLink string `xml:"isPermaLink,attr"`
	Value       string `xml:",chardata"`
}

type rssSrc struct {
	URL  string `xml:"url,attr"`
	Name string `xml:",chardata"`
}

// writeFeed 写出站点级 RSS（最新 maxFeed 篇文章的聚合时间线），供阅读器直接订阅本站。
func writeFeed(path, generatedAt string, now time.Time, items []siteBlog, latest []latestPost) (int, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return 0, err
	}
	doc := rssDoc{
		Version: "2.0",
		Atom:    "http://www.w3.org/2005/Atom",
		Channel: rssChannel{
			Title:         SiteName,
			Link:          SiteURL + "/",
			Description:   SiteTagline + "中文独立博客目录的最新文章聚合。",
			Language:      "zh-CN",
			LastBuildDate: now.UTC().Format(time.RFC1123Z),
			Generator:     "bloglist",
			AtomLink:      rssAtom{Href: SiteURL + "/feed.xml", Rel: "self", Type: "application/rss+xml"},
		},
	}
	bySlug := make(map[string]siteBlog, len(items))
	for _, it := range items {
		bySlug[it.Slug] = it
	}
	for _, p := range latest {
		if len(doc.Channel.Items) >= maxFeed {
			break
		}
		if !strings.HasPrefix(p.URL, "http://") && !strings.HasPrefix(p.URL, "https://") {
			continue
		}
		b, ok := bySlug[p.BlogSlug]
		if !ok {
			continue
		}
		it := rssItem{
			Title:   p.Title,
			Link:    p.URL,
			GUID:    rssGUID{IsPermaLink: "true", Value: p.URL},
			PubDate: feedPubDate(p),
			Source:  &rssSrc{URL: SiteURL + "/b/" + p.BlogSlug + "/", Name: b.Name},
		}
		doc.Channel.Items = append(doc.Channel.Items, it)
	}
	out, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		return 0, err
	}
	data := append([]byte(xml.Header), out...)
	data = append(data, '\n')
	return len(doc.Channel.Items), os.WriteFile(path, data, 0o644)
}

// slugify 生成用于静态路径的 slug：保留字母、数字、连字符与中日韩文字，其余（含域名里的点）替换为连字符。
// 注意：slug 会作为 /b/<slug>/ 目录名；若保留域名中的点（如 1a23.com），部分静态托管会把带点的目录
// 当成文件名而不做 index.html 回退，导致详情页 404，因此这里统一把点转成连字符（1a23-com）。
func slugify(s string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		ok := unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-'
		if ok {
			b.WriteRune(r)
			prevDash = false
			continue
		}
		if !prevDash {
			b.WriteByte('-')
			prevDash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "blog"
	}
	return out
}

func uniqueSlug(base string, id int64, used map[string]bool) string {
	if used[base] {
		return fmt.Sprintf("%s-%d", base, id)
	}
	return base
}

func hostOf(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	h := strings.ToLower(u.Hostname())
	return strings.TrimPrefix(h, "www.")
}
