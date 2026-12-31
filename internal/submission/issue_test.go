package submission

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseIssueBodyForm(t *testing.T) {
	body := `### 博客名称

张三的博客

### 博客地址

<https://blog.example.com/posts/>

### RSS 地址

[Feed](https://blog.example.com/atom.xml)

### 标签

编程, 生活；编程、随笔

### 联系方式（可选）

zhangsan@example.com

### 备注（可选）

_No response_

### 确认事项

- [X] 我确认该博客为个人独立站点`
	f, err := ParseIssueBody(body)
	if err != nil {
		t.Fatalf("ParseIssueBody: %v", err)
	}
	if f.Name != "张三的博客" {
		t.Errorf("名称不符: %q", f.Name)
	}
	if f.URL != "https://blog.example.com/posts/" {
		t.Errorf("地址解析不符: %q", f.URL)
	}
	if f.FeedURL != "https://blog.example.com/atom.xml" {
		t.Errorf("RSS 解析不符: %q", f.FeedURL)
	}
	if f.Tags != "编程;生活;随笔" {
		t.Errorf("标签应去重并以分号连接: %q", f.Tags)
	}
	if f.Contact != "zhangsan@example.com" {
		t.Errorf("联系方式不符: %q", f.Contact)
	}
	if f.Note != "" {
		t.Errorf("_No response_ 应视为空: %q", f.Note)
	}
}

func TestParseIssueBodyKeyValueAndErrors(t *testing.T) {
	body := "名称：李四笔记\n地址: https://lisi.example\nRSS: https://lisi.example/feed.xml\n标签: 前端 / 随笔"
	f, err := ParseIssueBody(body)
	if err != nil {
		t.Fatalf("纯键值格式解析失败: %v", err)
	}
	if f.Name != "李四笔记" || f.URL != "https://lisi.example" || f.FeedURL != "https://lisi.example/feed.xml" {
		t.Errorf("键值格式解析不符: %+v", f)
	}
	if f.Tags != "前端;随笔" {
		t.Errorf("标签解析不符: %q", f.Tags)
	}

	cases := []struct {
		name string
		body string
		want string
	}{
		{"缺名称", "### 博客地址\n\nhttps://x.example", "博客名称"},
		{"缺地址", "### 博客名称\n\nX", "博客地址"},
		{"地址非 http", "### 博客名称\n\nX\n\n### 博客地址\n\nftp://x.example", "http"},
		{"RSS 非 http", "### 博客名称\n\nX\n\n### 博客地址\n\nhttps://x.example\n\n### RSS 地址\n\njavascript:alert(1)", "RSS"},
	}
	for _, c := range cases {
		if _, err := ParseIssueBody(c.body); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: 期望错误包含 %q，实际 %v", c.name, c.want, err)
		}
	}
}

func TestFetchSubmissionIssues(t *testing.T) {
	var gotAuth, gotPath, gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"number": 1, "title": "[收录] 张三的博客", "body": "### 博客名称\n\n张三\n\n### 博客地址\n\nhttps://a.example", "state": "open", "labels": []any{}},
			{"number": 2, "title": "修复一个 bug", "body": "无关", "state": "open", "labels": []any{map[string]string{"name": "bug"}}},
			{"number": 3, "title": "求推荐", "body": "### 博客名称\n\n某博客\n\n### 博客地址\n\nhttps://c.example", "state": "open", "labels": []any{map[string]string{"name": "submission"}}},
			{"number": 4, "title": "[收录] 其实是个 PR", "body": "", "state": "open", "pull_request": map[string]string{"url": "https://api.github.com/x"}},
			{"number": 5, "title": "【收录】旧格式标题", "body": "### 博客名称\n\n旧\n\n### 博客地址\n\nhttps://e.example", "state": "open", "labels": []any{}},
		})
	}))
	defer srv.Close()

	issues, err := FetchSubmissionIssues(context.Background(), srv.Client(), FetchOptions{
		APIBase: srv.URL, Repo: "me/bloglist", Token: "secret", Limit: 10,
	})
	if err != nil {
		t.Fatalf("FetchSubmissionIssues: %v", err)
	}
	if len(issues) != 3 {
		t.Fatalf("应筛出 3 条投稿 Issue，实际 %d: %+v", len(issues), issues)
	}
	nums := []int{issues[0].Number, issues[1].Number, issues[2].Number}
	if nums[0] != 1 || nums[1] != 3 || nums[2] != 5 {
		t.Errorf("Issue 编号不符: %v", nums)
	}
	if gotAuth != "Bearer secret" {
		t.Errorf("未携带 Token: %q", gotAuth)
	}
	if gotPath != "/repos/me/bloglist/issues" {
		t.Errorf("请求路径不符: %q", gotPath)
	}
	if !strings.Contains(gotQuery, "state=open") || !strings.Contains(gotQuery, "per_page=100") {
		t.Errorf("查询参数不符: %q", gotQuery)
	}
}

func TestFetchSubmissionIssuesErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"API rate limit exceeded"}`))
	}))
	defer srv.Close()
	for _, repo := range []string{"", "bad"} {
		if _, err := FetchSubmissionIssues(context.Background(), srv.Client(), FetchOptions{APIBase: srv.URL, Repo: repo}); err == nil {
			t.Errorf("非法 repo %q 应报错", repo)
		}
	}
	_, err := FetchSubmissionIssues(context.Background(), srv.Client(), FetchOptions{APIBase: srv.URL, Repo: "me/bloglist"})
	if err == nil || !strings.Contains(err.Error(), "限速") {
		t.Errorf("403 应提示限速，实际 %v", err)
	}
}

func TestIssueURL(t *testing.T) {
	if got := IssueURL("me/bloglist", 12); got != "https://github.com/me/bloglist/issues/12" {
		t.Errorf("IssueURL: %q", got)
	}
}
