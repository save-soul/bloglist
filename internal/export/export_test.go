package export

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"bloglist/internal/model"
	"bloglist/internal/store"
)

func TestExportFeaturedAndFeed(t *testing.T) {
	dir := t.TempDir()
	siteDir := filepath.Join(dir, "site")
	s, err := store.Open(filepath.Join(dir, "blogs.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()
	now := "2026-12-31T12:00:00Z"
	if _, err := s.Apply([]model.CSVRow{
		{Name: "Alpha & Co", URL: "https://alpha.example", Feed: "https://alpha.example/feed", Tags: "技术"},
		{Name: "Beta <笔记>", URL: "https://beta.example", Feed: "https://beta.example/feed", Tags: "生活"},
		{Name: "Gamma", URL: "https://gamma.example", Feed: "https://gamma.example/feed", Tags: "随笔"},
	}, map[string]model.UpstreamStatus{
		"alpha.example": {State: model.StateActive},
		"beta.example":  {State: model.StateActive},
		"gamma.example": {State: model.StateActive},
	}, now); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if _, _, err := s.SetOverride("alpha.example", "featured", "true", now); err != nil {
		t.Fatalf("featured: %v", err)
	}
	if _, _, err := s.SetOverride("gamma.example", "hidden", "true", now); err != nil {
		t.Fatalf("hidden: %v", err)
	}

	blogs, _ := s.ListBlogs()
	var alpha, beta, gamma model.Blog
	for _, b := range blogs {
		switch b.URLKey {
		case "alpha.example":
			alpha = b
		case "beta.example":
			beta = b
		case "gamma.example":
			gamma = b
		}
	}
	if _, err := s.SaveCrawlSuccess(alpha.ID, now, "", "", "", []model.Post{
		{URLKey: "a1", Title: "第一篇 & 教程", URL: "https://alpha.example/p/1", PublishedAt: "2026-12-30T08:00:00Z", FetchedAt: now},
		{URLKey: "a2", Title: "第二篇", URL: "https://alpha.example/p/2", PublishedAt: "2026-12-29T08:00:00Z", FetchedAt: now},
	}); err != nil {
		t.Fatalf("SaveCrawlSuccess alpha: %v", err)
	}
	if _, err := s.SaveCrawlSuccess(beta.ID, now, "", "", "", []model.Post{
		{URLKey: "b1", Title: "Beta 的文章", URL: "https://beta.example/p/1", PublishedAt: "2026-12-30T10:00:00Z", FetchedAt: now},
	}); err != nil {
		t.Fatalf("SaveCrawlSuccess beta: %v", err)
	}
	_ = gamma

	rep, err := Export(s, siteDir, now)
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	if rep.Blogs != 2 || rep.Featured != 1 || rep.FeedItems != 3 || rep.OPML != 2 {
		t.Fatalf("统计不符: %+v", rep)
	}

	// blogs.json：featured 只落在被标记的博客上，隐藏博客不导出。
	raw, err := os.ReadFile(filepath.Join(siteDir, "src", "data", "blogs.json"))
	if err != nil {
		t.Fatalf("读取 blogs.json: %v", err)
	}
	var doc struct {
		Blogs []map[string]any `json:"blogs"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("解析 blogs.json: %v", err)
	}
	featured := map[string]any{}
	for _, b := range doc.Blogs {
		if b["host"] == "gamma.example" {
			t.Errorf("隐藏博客不应出现在 blogs.json")
		}
		if v, ok := b["featured"]; ok {
			featured[b["host"].(string)] = v
		}
	}
	if featured["alpha.example"] != true || len(featured) != 1 {
		t.Errorf("featured 标记不符: %+v", featured)
	}

	// feed.xml：合法 RSS 2.0，条目按时间倒序，XML 特殊字符正确转义，source 指向站内博客页。
	feedRaw, err := os.ReadFile(filepath.Join(siteDir, "public", "feed.xml"))
	if err != nil {
		t.Fatalf("读取 feed.xml: %v", err)
	}
	var rss struct {
		Version string `xml:"version,attr"`
		Channel struct {
			Title string `xml:"title"`
			Link  string `xml:"link"`
			Items []struct {
				Title   string `xml:"title"`
				Link    string `xml:"link"`
				PubDate string `xml:"pubDate"`
				Source  struct {
					URL  string `xml:"url,attr"`
					Text string `xml:",chardata"`
				} `xml:"source"`
			} `xml:"item"`
		} `xml:"channel"`
	}
	if err := xml.Unmarshal(feedRaw, &rss); err != nil {
		t.Fatalf("解析 feed.xml 失败: %v\n%s", err, feedRaw)
	}
	if rss.Version != "2.0" || rss.Channel.Title != SiteName {
		t.Errorf("channel 信息不符: %+v", rss.Channel)
	}
	for _, want := range []string{
		`xmlns:atom="http://www.w3.org/2005/Atom"`,
		`<link>` + SiteURL + `/</link>`,
		`<atom:link href="` + SiteURL + `/feed.xml" rel="self" type="application/rss+xml"></atom:link>`,
		`<language>zh-CN</language>`,
	} {
		if !strings.Contains(string(feedRaw), want) {
			t.Errorf("feed.xml 缺少 %s", want)
		}
	}
	if len(rss.Channel.Items) != 3 {
		t.Fatalf("应有 3 条 feed 条目，实际 %d", len(rss.Channel.Items))
	}
	if strings.Contains(string(feedRaw), "gamma.example") {
		t.Errorf("隐藏博客的文章不应进入 feed")
	}
	if rss.Channel.Items[0].Title != "Beta 的文章" || rss.Channel.Items[0].Link != "https://beta.example/p/1" {
		t.Errorf("最新条目不符: %+v", rss.Channel.Items[0])
	}
	if rss.Channel.Items[1].Title != "第一篇 & 教程" || rss.Channel.Items[1].Source.Text != "Alpha & Co" {
		t.Errorf("特殊字符或 source 名称不符: %+v", rss.Channel.Items[1])
	}
	if rss.Channel.Items[1].Source.URL != SiteURL+"/b/alpha.example/" {
		t.Errorf("source url 应为站内博客页: %+v", rss.Channel.Items[1].Source)
	}
	if rss.Channel.Items[0].PubDate != "Wed, 30 Dec 2026 10:00:00 +0000" {
		t.Errorf("pubDate 格式不符: %q", rss.Channel.Items[0].PubDate)
	}
	if strings.Contains(string(feedRaw), "独立博客导航") {
		t.Errorf("feed 中不应再有旧站名")
	}
}

func TestFeedLimitAndSlug(t *testing.T) {
	dir := t.TempDir()
	siteDir := filepath.Join(dir, "site")
	s, err := store.Open(filepath.Join(dir, "blogs.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()
	now := "2026-12-31T12:00:00Z"
	if _, err := s.Apply([]model.CSVRow{{Name: "Big", URL: "https://big.example", Feed: "https://big.example/feed"}},
		map[string]model.UpstreamStatus{"big.example": {State: model.StateActive}}, now); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	blogs, _ := s.ListBlogs()
	posts := make([]model.Post, 0, maxFeed+20)
	for i := 0; i < maxFeed+20; i++ {
		posts = append(posts, model.Post{
			URLKey:      fmt.Sprintf("k%d", i),
			Title:       fmt.Sprintf("Post %d", i),
			URL:         fmt.Sprintf("https://big.example/p/%d", i),
			PublishedAt: fmt.Sprintf("2026-12-30T%02d:%02d:00Z", 23-i/60, 59-i%60),
			FetchedAt:   now,
		})
	}
	if _, err := s.SaveCrawlSuccess(blogs[0].ID, now, "", "", "", posts); err != nil {
		t.Fatalf("SaveCrawlSuccess: %v", err)
	}
	rep, err := Export(s, siteDir, now)
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	if rep.FeedItems != maxFeed {
		t.Errorf("feed 应截断到 %d 条，实际 %d", maxFeed, rep.FeedItems)
	}
	if Slug("www.ruanyifeng.com") != "www.ruanyifeng.com" || Slug("  ") != "blog" {
		t.Errorf("Slug 行为不符: %q %q", Slug("www.ruanyifeng.com"), Slug("  "))
	}
}
