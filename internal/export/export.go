// Package export 把 SQLite 中的博客数据导出为站点可消费的静态文件：
// site/src/data/blogs.json 与 site/public/feed.opml。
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
	"unicode"

	"bloglist/internal/model"
	"bloglist/internal/store"
	"bloglist/internal/upstream"
)

const UpstreamRepo = "https://github.com/timqian/chinese-independent-blogs"

type siteBlog struct {
	ID         int64    `json:"id"`
	Slug       string   `json:"slug"`
	Name       string   `json:"name"`
	URL        string   `json:"url"`
	Host       string   `json:"host"`
	Feed       string   `json:"feed,omitempty"`
	Tags       []string `json:"tags"`
	Status     string   `json:"status"`
	FailReason string   `json:"failReason,omitempty"`
	Source     string   `json:"source"`
	FirstSeen  string   `json:"firstSeen"`
}

// Report 是导出结果的简要统计。
type Report struct {
	Blogs  int
	Active int
	Dead   int
	Other  int
	Feed   int
	Tags   int
	OPML   int
}

// Export 生成站点数据文件。
func Export(s *store.Store, siteDir, generatedAt string) (Report, error) {
	var rep Report
	blogs, err := s.ListBlogs()
	if err != nil {
		return rep, err
	}

	usedSlugs := map[string]bool{}
	items := make([]siteBlog, 0, len(blogs))
	tagSet := map[string]struct{}{}

	for _, b := range blogs {
		name := b.Name
		if v := strings.TrimSpace(b.OverrideName); v != "" {
			name = v
		}
		tagsRaw := b.TagsRaw
		if v := strings.TrimSpace(b.OverrideTags); v != "" {
			tagsRaw = v
		}
		if b.Hidden {
			continue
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
		}

		host := b.URLKey
		if h := hostOf(b.URL); h != "" {
			host = h
		}
		slug := uniqueSlug(slugify(b.URLKey), b.ID, usedSlugs)
		usedSlugs[slug] = true

		feed := strings.TrimSpace(b.FeedURL)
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
		})
	}
	rep.Blogs = len(items)
	rep.Tags = len(tagSet)

	if err := writeJSON(filepath.Join(siteDir, "src", "data", "blogs.json"), generatedAt, items); err != nil {
		return rep, err
	}
	n, err := writeOPML(filepath.Join(siteDir, "public", "feed.opml"), items)
	if err != nil {
		return rep, err
	}
	rep.OPML = n
	return rep, nil
}

func writeJSON(path, generatedAt string, items []siteBlog) error {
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
