// Package export 把 SQLite 中的博客与文章导出为站点可消费的静态文件：
// site/src/data/blogs.json、posts.json、blogPosts.json 与 site/public/feed.opml。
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
	maxLatest    = 300
	maxPerBlog   = 8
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
	Latest       int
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

	latest := make([]latestPost, 0, maxLatest)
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
		if len(latest) < maxLatest {
			date := ""
			if !eff[idx].IsZero() {
				date = eff[idx].UTC().Format("2006-01-02")
			}
			latest = append(latest, latestPost{
				BlogSlug:    b.Slug,
				Blog:        b.Name,
				Title:       p.Title,
				URL:         p.URL,
				PublishedAt: p.PublishedAt,
				FetchedAt:   p.FetchedAt,
				Date:        date,
			})
		}
	}
	for id, t := range latestByBlog {
		if pos, ok := indexByID[id]; ok {
			items[pos].LatestPostAt = t.UTC().Format(time.RFC3339)
		}
	}
	rep.Latest = len(latest)

	srcDir := filepath.Join(siteDir, "src", "data")
	if err := writeBlogs(filepath.Join(srcDir, "blogs.json"), generatedAt, items); err != nil {
		return rep, err
	}
	if err := writePosts(filepath.Join(srcDir, "posts.json"), generatedAt, len(posts), rep.CrawledBlogs, latest); err != nil {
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

func writePosts(path, generatedAt string, total, crawled int, latest []latestPost) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	var buf bytes.Buffer
	buf.WriteString("{\n")
	fmt.Fprintf(&buf, "  \"generatedAt\": %s,\n", mustJSON(generatedAt))
	fmt.Fprintf(&buf, "  \"totalPosts\": %d,\n", total)
	fmt.Fprintf(&buf, "  \"crawledBlogs\": %d,\n", crawled)
	buf.WriteString("  \"latest\": [\n")
	for i, it := range latest {
		line, err := json.Marshal(it)
		if err != nil {
			return err
		}
		buf.WriteString("    ")
		buf.Write(line)
		if i < len(latest)-1 {
			buf.WriteString(",")
		}
		buf.WriteString("\n")
	}
	buf.WriteString("  ]\n}\n")
	return os.WriteFile(path, buf.Bytes(), 0o644)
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
	doc := opmlDoc{Version: "2.0", Head: opmlHead{Title: "独立博客导航 · 订阅列表"}}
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

// slugify 生成用于静态路径的 slug：保留字母、数字、点、连字符与中日韩文字，其余替换为连字符。
func slugify(s string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		ok := unicode.IsLetter(r) || unicode.IsDigit(r) || r == '.' || r == '-'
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
	out := strings.Trim(b.String(), "-.")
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
