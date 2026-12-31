package store

import (
	"path/filepath"
	"testing"

	"bloglist/internal/model"
)

func TestOverrideWorkflow(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "ov.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()
	now := "2026-12-31T12:00:00Z"
	if _, err := s.Apply([]model.CSVRow{
		{Name: "Alpha", URL: "https://alpha.example", Feed: "https://alpha.example/feed", Tags: "旧标签"},
		{Name: "Beta", URL: "https://beta.example", Feed: "https://beta.example/feed"},
	}, map[string]model.UpstreamStatus{
		"alpha.example": {State: model.StateActive},
		"beta.example":  {State: model.StateActive},
	}, now); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	// 设置各字段覆盖。
	if _, v, err := s.SetOverride("https://www.alpha.example/", "name", "  Alpha 新名  ", now); err != nil || v != "Alpha 新名" {
		t.Fatalf("set name: %q %v", v, err)
	}
	if _, _, err := s.SetOverride("alpha.example", "tags", "编程;独立博客", now); err != nil {
		t.Fatalf("set tags: %v", err)
	}
	if _, _, err := s.SetOverride("alpha.example", "feed", "https://new.alpha.example/atom.xml", now); err != nil {
		t.Fatalf("set feed: %v", err)
	}
	if _, v, err := s.SetOverride("alpha.example", "hidden", "true", now); err != nil || v != "1" {
		t.Fatalf("set hidden: %q %v", v, err)
	}

	blogs, _ := s.ListBlogs()
	var alpha model.Blog
	for _, b := range blogs {
		if b.URLKey == "alpha.example" {
			alpha = b
		}
	}
	if alpha.OverrideName != "Alpha 新名" || alpha.OverrideTags != "编程;独立博客" || alpha.OverrideFeed != "https://new.alpha.example/atom.xml" || !alpha.Hidden {
		t.Fatalf("覆盖层字段不符: %+v", alpha)
	}
	// 覆盖值不修改上游原始字段。
	if alpha.Name != "Alpha" || alpha.TagsRaw != "旧标签" || alpha.FeedURL != "https://alpha.example/feed" {
		t.Errorf("覆盖层不应改动上游字段: %+v", alpha)
	}

	// 隐藏的博客不进入抓取队列；其他博客使用默认 feed。
	targets, err := s.DueCrawlTargets(now, false, 0, "")
	if err != nil {
		t.Fatalf("DueCrawlTargets: %v", err)
	}
	if len(targets) != 1 || targets[0].URLKey != "beta.example" {
		t.Fatalf("隐藏的 alpha 不应被抓取，实际 %+v", targets)
	}

	// 取消隐藏后，抓取使用覆盖后的 feed。
	if _, _, err := s.SetOverride("alpha.example", "hidden", "false", now); err != nil {
		t.Fatalf("unhide: %v", err)
	}
	targets, _ = s.DueCrawlTargets(now, false, 0, "")
	byKey := map[string]model.CrawlTarget{}
	for _, tg := range targets {
		byKey[tg.URLKey] = tg
	}
	if byKey["alpha.example"].FeedURL != "https://new.alpha.example/atom.xml" {
		t.Errorf("抓取应使用覆盖后的 feed，实际 %q", byKey["alpha.example"].FeedURL)
	}
	if byKey["beta.example"].FeedURL != "https://beta.example/feed" {
		t.Errorf("未覆盖的博客应使用原始 feed，实际 %q", byKey["beta.example"].FeedURL)
	}

	// 覆盖列表。
	ovs, err := s.ListOverrides()
	if err != nil {
		t.Fatalf("ListOverrides: %v", err)
	}
	if len(ovs) != 4 {
		t.Fatalf("应有 4 条覆盖，实际 %d", len(ovs))
	}
	if ovs[0].URLKey != "alpha.example" || ovs[0].BlogName != "Alpha" {
		t.Errorf("覆盖列表应带博客信息: %+v", ovs[0])
	}

	// 清除单个字段与全部字段。
	if n, err := s.ClearOverride("alpha.example", "feed", now); err != nil || n != 1 {
		t.Fatalf("clear feed: n=%d err=%v", n, err)
	}
	targets, _ = s.DueCrawlTargets(now, false, 0, "alpha.example")
	if len(targets) != 1 || targets[0].FeedURL != "https://alpha.example/feed" {
		t.Errorf("清除 feed 覆盖后应回退到上游 feed: %+v", targets)
	}
	if n, err := s.ClearOverride("alpha.example", "all", now); err != nil || n != 3 {
		t.Fatalf("clear all: n=%d err=%v", n, err)
	}
	if ovs, _ := s.ListOverrides(); len(ovs) != 0 {
		t.Errorf("清除后不应有覆盖记录: %+v", ovs)
	}

	// 非法输入。
	if _, _, err := s.SetOverride("alpha.example", "name", "  ", now); err == nil {
		t.Errorf("空名称应报错")
	}
	if _, _, err := s.SetOverride("alpha.example", "feed", "ftp://x", now); err == nil {
		t.Errorf("非 http feed 应报错")
	}
	if _, _, err := s.SetOverride("alpha.example", "hidden", "maybe", now); err == nil {
		t.Errorf("非法 hidden 值应报错")
	}
	if _, _, err := s.SetOverride("alpha.example", "color", "red", now); err == nil {
		t.Errorf("未知字段应报错")
	}
	if _, _, err := s.SetOverride("missing.example", "name", "X", now); err == nil {
		t.Errorf("不存在的域名应报错")
	}
}

func TestFeaturedOverride(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "feat.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()
	now := "2026-12-31T12:00:00Z"
	if _, err := s.Apply([]model.CSVRow{{Name: "Alpha", URL: "https://alpha.example"}},
		map[string]model.UpstreamStatus{"alpha.example": {State: model.StateActive}}, now); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if _, v, err := s.SetOverride("alpha.example", "featured", "true", now); err != nil || v != "1" {
		t.Fatalf("set featured: %q %v", v, err)
	}
	blogs, _ := s.ListBlogs()
	if len(blogs) != 1 || !blogs[0].Featured || blogs[0].Hidden {
		t.Fatalf("featured 覆盖未生效: %+v", blogs)
	}
	if _, _, err := s.SetOverride("alpha.example", "featured", "maybe", now); err == nil {
		t.Errorf("非法 featured 值应报错")
	}
	if n, err := s.ClearOverride("alpha.example", "featured", now); err != nil || n != 1 {
		t.Fatalf("clear featured: n=%d err=%v", n, err)
	}
	blogs, _ = s.ListBlogs()
	if blogs[0].Featured {
		t.Errorf("清除后不应再是精选")
	}
}
