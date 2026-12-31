package store

import (
	"path/filepath"
	"testing"

	"bloglist/internal/model"
)

func TestApplyMergeRules(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	s, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()

	rows := []model.CSVRow{
		{Name: "Alpha", URL: "https://www.alpha.example", Feed: "https://alpha.example/feed", Tags: "编程"},
		{Name: "Beta", URL: "https://beta.example", Feed: "https://beta.example/feed", Tags: "随笔"},
	}
	states := map[string]model.UpstreamStatus{
		"alpha.example": {State: model.StateActive},
		"beta.example":  {State: model.StateDead, FailReason: "HTTP 404"},
	}
	now := "2026-01-01T00:00:00Z"
	rep, err := s.Apply(rows, states, now)
	if err != nil {
		t.Fatalf("Apply 1: %v", err)
	}
	if rep.New != 2 || rep.Active != 1 || rep.Dead != 1 {
		t.Fatalf("第一次合并结果不符: %+v", rep)
	}

	// 一条本地收录的博客，之后上游也收录了同一域名：应保留本地名称与 source=local，只更新上游状态。
	if _, err := s.db.Exec(`INSERT INTO blogs (url_key, name, url, feed_url, tags_raw, source, upstream_state, first_seen, updated_at)
		VALUES ('gamma.example', 'Gamma 本地名', 'https://gamma.example', '', '本地', 'local', 'unlisted', ?, ?)`, now, now); err != nil {
		t.Fatalf("插入本地条目: %v", err)
	}
	rows2 := append(rows, model.CSVRow{Name: "Gamma 上游名", URL: "https://gamma.example", Tags: "上游"})
	states["gamma.example"] = model.UpstreamStatus{State: model.StateActive}
	if _, err := s.Apply(rows2, states, now); err != nil {
		t.Fatalf("Apply 2: %v", err)
	}

	// 上游不再包含 Beta：应标为 removed 而不是删除。
	rep, err = s.Apply(rows2[:1], states, now)
	if err != nil {
		t.Fatalf("Apply 3: %v", err)
	}
	if rep.Removed != 1 {
		t.Fatalf("应标记 1 条移除，实际 %+v", rep)
	}

	// 本地覆盖层：改名称与隐藏。
	blogs, err := s.ListBlogs()
	if err != nil {
		t.Fatalf("ListBlogs: %v", err)
	}
	byKey := map[string]model.Blog{}
	for _, b := range blogs {
		byKey[b.URLKey] = b
	}
	if len(byKey) != 3 {
		t.Fatalf("应保留 3 条（含已移除），实际 %d", len(byKey))
	}
	if b := byKey["beta.example"]; b.UpstreamState != model.StateRemoved {
		t.Errorf("beta 状态应为 removed，实际 %q", b.UpstreamState)
	}
	if b := byKey["gamma.example"]; b.Source != model.SourceLocal || b.Name != "Gamma 本地名" || b.UpstreamState != model.StateActive {
		t.Errorf("本地条目被上游覆盖: %+v", b)
	}
	gammaID := byKey["gamma.example"].ID
	if _, err := s.db.Exec(`INSERT INTO blog_overrides (blog_id, field, value, updated_at) VALUES (?, 'name', 'Gamma 新名', ?), (?, 'hidden', '1', ?)`, gammaID, now, gammaID, now); err != nil {
		t.Fatalf("写入覆盖: %v", err)
	}
	blogs, _ = s.ListBlogs()
	for _, b := range blogs {
		if b.URLKey == "gamma.example" && (b.OverrideName != "Gamma 新名" || !b.Hidden) {
			t.Errorf("覆盖层未生效: %+v", b)
		}
	}
}
