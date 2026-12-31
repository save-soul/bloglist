package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"bloglist/internal/store"
)

func TestRunConditionalRequestsAndBackoff(t *testing.T) {
	t0 := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	now := t0

	code := http.StatusOK
	var mu sync.Mutex
	seenINM := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		c := code
		seenINM = r.Header.Get("If-None-Match")
		mu.Unlock()
		if c != http.StatusOK {
			w.WriteHeader(c)
			return
		}
		if seenINM == `"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		w.Header().Set("Content-Type", "application/rss+xml")
		item1 := t0.Add(-time.Hour).Format(time.RFC1123Z)
		fmt.Fprintf(w, `<rss version="2.0"><channel><title>T</title>
<item><title>Post A</title><link>https://test.example/a</link><guid>https://test.example/a</guid><pubDate>%s</pubDate></item>
<item><title>Post B</title><link>https://test.example/b</link><guid>https://test.example/b</guid><pubDate>%s</pubDate></item>
</channel></rss>`, item1, item1)
	}))
	defer srv.Close()

	s, err := store.Open(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	id, created, err := s.AddLocal("Test", "https://test.example", srv.URL+"/feed", "测试", t0.Format(time.RFC3339))
	if err != nil || !created {
		t.Fatalf("AddLocal: id=%d created=%v err=%v", id, created, err)
	}

	opts := Options{Concurrency: 2, Timeout: 3 * time.Second, Now: func() time.Time { return now }, ProgressEvery: 100}

	rep, err := Run(context.Background(), s, opts)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Due != 1 || rep.OK != 1 || rep.NewPosts != 2 {
		t.Fatalf("第一次抓取结果不符: %+v", rep)
	}
	if rep.Duration <= 0 {
		t.Errorf("Duration 应大于 0，实际 %v", rep.Duration)
	}

	// 最近一篇文章在 1 小时内 → 下次抓取间隔 1 小时。
	now = t0.Add(30 * time.Minute)
	if targets, _ := s.DueCrawlTargets(now.Format(time.RFC3339), false, 0, ""); len(targets) != 0 {
		t.Fatalf("30 分钟后不应到期，实际到期 %d 个", len(targets))
	}
	now = t0.Add(61 * time.Minute)
	rep, err = Run(context.Background(), s, opts)
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	gotINM := seenINM
	mu.Unlock()
	if gotINM != `"v1"` {
		t.Errorf("第二次抓取未带 If-None-Match，实际 %q", gotINM)
	}
	if rep.Due != 1 || rep.NotModified != 1 || rep.NewPosts != 0 {
		t.Fatalf("第二次抓取应命中 304: %+v", rep)
	}
	posts, _ := s.AllPosts()
	if len(posts) != 2 {
		t.Fatalf("304 后文章数应仍为 2，实际 %d", len(posts))
	}

	// 服务端返回 500：记录失败并按 15 分钟退避。
	mu.Lock()
	code = http.StatusInternalServerError
	mu.Unlock()
	now = t0.Add(3 * time.Hour)
	rep, err = Run(context.Background(), s, opts)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Failed != 1 || len(rep.Failures) != 1 {
		t.Fatalf("应记录 1 次失败: %+v", rep)
	}
	now = t0.Add(3*time.Hour + 10*time.Minute)
	if targets, _ := s.DueCrawlTargets(now.Format(time.RFC3339), false, 0, ""); len(targets) != 0 {
		t.Fatalf("失败后 10 分钟不应到期")
	}
	now = t0.Add(3*time.Hour + 16*time.Minute)
	if targets, _ := s.DueCrawlTargets(now.Format(time.RFC3339), false, 0, ""); len(targets) != 1 {
		t.Fatalf("失败后 16 分钟应到期")
	}

	// 恢复 200/304 均视为成功：失败计数归零、错误清空（缓存的 ETag 仍然有效，服务端返回 304）。
	mu.Lock()
	code = http.StatusOK
	mu.Unlock()
	rep, err = Run(context.Background(), s, opts)
	if err != nil {
		t.Fatal(err)
	}
	if rep.OK+rep.NotModified != 1 || rep.Failed != 0 {
		t.Fatalf("恢复后应抓取成功: %+v", rep)
	}
	blogs, _ := s.ListBlogs()
	if len(blogs) != 1 || blogs[0].CrawlError != "" || blogs[0].LastOkAt == "" {
		t.Fatalf("恢复后抓取状态应清空错误: %+v", blogs)
	}
}

func TestScheduleHelpers(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	if got := nextInterval(time.Time{}, now); got != 24*time.Hour {
		t.Errorf("无文章时应 24h，实际 %v", got)
	}
	if got := nextInterval(now.Add(-2*24*time.Hour), now); got != time.Hour {
		t.Errorf("30 天内应 1h，实际 %v", got)
	}
	if got := nextInterval(now.Add(-60*24*time.Hour), now); got != 4*time.Hour {
		t.Errorf("一年内应 4h，实际 %v", got)
	}
	if got := nextInterval(now.Add(-400*24*time.Hour), now); got != 24*time.Hour {
		t.Errorf("超过一年应 24h，实际 %v", got)
	}
	if got := failureBackoff(1); got != 15*time.Minute {
		t.Errorf("首次失败应 15m，实际 %v", got)
	}
	if got := failureBackoff(10); got != 16*time.Hour {
		t.Errorf("第 10 次失败应封顶 16h，实际 %v", got)
	}
}
