package submission

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestReplyAndCloseIssue(t *testing.T) {
	type call struct {
		Method string
		Path   string
		Auth   string
		Body   string
	}
	var mu sync.Mutex
	var calls []call
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		calls = append(calls, call{Method: r.Method, Path: r.URL.Path, Auth: r.Header.Get("Authorization"), Body: string(b)})
		code := status
		mu.Unlock()
		if code >= 300 {
			w.WriteHeader(code)
			_, _ = w.Write([]byte(`{"message":"boom"}`))
			return
		}
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":1}`))
			return
		}
		_, _ = w.Write([]byte(`{"state":"closed"}`))
	}))
	defer srv.Close()

	opts := ReplyOptions{APIBase: srv.URL + "/", Repo: "me/bloglist", Token: "t0ken"}
	if err := ReplyAndCloseIssue(context.Background(), srv.Client(), opts, 12, "已收录，谢谢投稿！"); err != nil {
		t.Fatalf("ReplyAndCloseIssue: %v", err)
	}
	if len(calls) != 2 {
		t.Fatalf("应发出 2 个请求（评论 + 关闭），实际 %d: %+v", len(calls), calls)
	}
	first, second := calls[0], calls[1]
	if first.Method != http.MethodPost || first.Path != "/repos/me/bloglist/issues/12/comments" {
		t.Errorf("评论请求不符: %+v", first)
	}
	var body map[string]string
	if err := json.Unmarshal([]byte(first.Body), &body); err != nil || body["body"] != "已收录，谢谢投稿！" {
		t.Errorf("评论内容不符: %s (%v)", first.Body, err)
	}
	if first.Auth != "Bearer t0ken" {
		t.Errorf("评论请求未带 Token: %q", first.Auth)
	}
	if second.Method != http.MethodPatch || second.Path != "/repos/me/bloglist/issues/12" {
		t.Errorf("关闭请求不符: %+v", second)
	}
	body = nil
	if err := json.Unmarshal([]byte(second.Body), &body); err != nil || body["state"] != "closed" {
		t.Errorf("关闭请求体不符: %s (%v)", second.Body, err)
	}

	// 评论失败时不关闭 Issue。
	mu.Lock()
	calls = nil
	status = http.StatusForbidden
	mu.Unlock()
	if err := ReplyAndCloseIssue(context.Background(), srv.Client(), opts, 13, "理由"); err == nil {
		t.Fatal("评论返回 403 时应报错")
	}
	mu.Lock()
	n := len(calls)
	mu.Unlock()
	if n != 1 {
		t.Errorf("评论失败后不应继续关闭 Issue，实际请求数 %d", n)
	}

	// 参数校验。
	if err := ReplyAndCloseIssue(context.Background(), srv.Client(), ReplyOptions{Repo: "bad"}, 1, "x"); err == nil {
		t.Error("非法 repo 应报错")
	}
	if err := ReplyAndCloseIssue(context.Background(), srv.Client(), opts, 0, "x"); err == nil {
		t.Error("非法 Issue 编号应报错")
	}
	if err := ReplyAndCloseIssue(context.Background(), srv.Client(), opts, 1, "  "); err == nil {
		t.Error("空评论应报错")
	}
}
