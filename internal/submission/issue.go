// Package submission 解析 GitHub Issue 形式的投稿，并通过 GitHub REST API 拉取、回复与关闭投稿 Issue。
package submission

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// Fields 是从一篇投稿 Issue 正文中解析出的字段。
type Fields struct {
	Name    string
	URL     string
	FeedURL string
	Tags    string
	Contact string
	Note    string
}

var urlRe = regexp.MustCompile(`https?://[^\s<>()\[\]"'）]+`)

// slashSepRe 把两侧有空格的斜杠视作标签分隔符（保留 C/C++ 这类写法）。
var slashSepRe = regexp.MustCompile(`\s+/\s+`)

// ParseIssueBody 解析 Issue 正文。支持两种格式：
//  1. GitHub Issue 表单生成的 “### 字段标题” 分段（投稿页与 .github/ISSUE_TEMPLATE 使用此格式）；
//  2. 每行 “键: 值” 的纯文本格式，方便手动开 Issue 时使用。
func ParseIssueBody(body string) (Fields, error) {
	var f Fields
	body = strings.ReplaceAll(strings.ReplaceAll(body, "\r\n", "\n"), "\r", "\n")
	body = strings.TrimPrefix(body, "\ufeff")

	if strings.Contains(body, "### ") {
		sections := parseSections(body)
		for heading, raw := range sections {
			val := cleanField(raw)
			key := strings.TrimSpace(heading)
			switch {
			case strings.HasPrefix(key, "博客名称"):
				f.Name = oneLine(val)
			case strings.HasPrefix(key, "博客地址"):
				if u := firstURL(val); u != "" {
					f.URL = u
				} else {
					f.URL = oneLine(val) // 保留原值，交给后续校验给出明确错误
				}
			case strings.Contains(strings.ToUpper(key), "RSS"):
				if u := firstURL(val); u != "" {
					f.FeedURL = u
				} else {
					f.FeedURL = oneLine(val)
				}
			case strings.HasPrefix(key, "标签"):
				f.Tags = normalizeTags(val)
			case strings.HasPrefix(key, "联系"):
				f.Contact = oneLine(val)
			case strings.HasPrefix(key, "备注"):
				f.Note = val
			}
		}
	} else {
		parseKeyValue(body, &f)
	}

	f.Name = strings.TrimSpace(f.Name)
	f.URL = strings.TrimSpace(f.URL)
	f.FeedURL = strings.TrimSpace(f.FeedURL)
	f.Contact = strings.TrimSpace(f.Contact)
	f.Note = strings.TrimSpace(f.Note)

	if f.Name == "" {
		return f, fmt.Errorf("缺少「博客名称」")
	}
	if f.URL == "" {
		return f, fmt.Errorf("缺少「博客地址」")
	}
	if !isHTTP(f.URL) {
		return f, fmt.Errorf("博客地址必须是 http(s) 链接: %s", f.URL)
	}
	if f.FeedURL != "" && !isHTTP(f.FeedURL) {
		return f, fmt.Errorf("RSS 地址必须是 http(s) 链接: %s", f.FeedURL)
	}
	return f, nil
}

func parseSections(body string) map[string]string {
	out := map[string]string{}
	var cur string
	var buf []string
	flush := func() {
		if cur != "" {
			out[cur] = strings.Join(buf, "\n")
		}
		buf = nil
	}
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, "### ") {
			flush()
			cur = strings.TrimSpace(strings.TrimPrefix(line, "### "))
			continue
		}
		if cur != "" {
			buf = append(buf, line)
		}
	}
	flush()
	return out
}

func parseKeyValue(body string, f *Fields) {
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(strings.TrimLeft(line, "-* "))
		if line == "" {
			continue
		}
		idx := strings.IndexAny(line, ":：")
		if idx <= 0 {
			continue
		}
		sep := 1
		if strings.HasPrefix(line[idx:], "：") {
			sep = len("：")
		}
		key := strings.TrimSpace(line[:idx])
		val := cleanField(line[idx+sep:])
		switch {
		case strings.Contains(key, "名称"):
			f.Name = oneLine(val)
		case strings.Contains(key, "地址") || strings.EqualFold(key, "url"):
			if u := firstURL(val); u != "" {
				f.URL = u
			} else {
				f.URL = oneLine(val)
			}
		case strings.Contains(strings.ToUpper(key), "RSS"):
			if u := firstURL(val); u != "" {
				f.FeedURL = u
			} else {
				f.FeedURL = oneLine(val)
			}
		case strings.Contains(key, "标签"):
			f.Tags = normalizeTags(val)
		case strings.Contains(key, "联系"):
			f.Contact = oneLine(val)
		case strings.Contains(key, "备注"):
			f.Note = val
		}
	}
}

func cleanField(raw string) string {
	lines := strings.Split(raw, "\n")
	var out []string
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if strings.EqualFold(t, "_No response_") || t == "_No response_" {
			continue
		}
		// 去掉 GitHub 模板里的 HTML 注释
		if strings.HasPrefix(t, "<!--") && strings.HasSuffix(t, "-->") {
			continue
		}
		out = append(out, strings.TrimRight(l, " \t"))
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func oneLine(s string) string {
	return strings.TrimSpace(strings.SplitN(s, "\n", 2)[0])
}

func firstURL(s string) string {
	m := urlRe.FindString(s)
	if m == "" {
		return ""
	}
	return strings.TrimRight(m, ".,;，。；、")
}

func isHTTP(s string) bool {
	s = strings.ToLower(strings.TrimSpace(s))
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
}

// normalizeTags 把逗号、顿号、换行等分隔的标签统一成以分号分隔并去重。
func normalizeTags(raw string) string {
	raw = slashSepRe.ReplaceAllString(raw, ";")
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		switch r {
		case ';', '；', ',', '，', '、', '\n', '\r', '|':
			return true
		}
		return false
	})
	seen := map[string]bool{}
	var out []string
	for _, p := range parts {
		t := strings.TrimSpace(p)
		if t == "" {
			continue
		}
		k := strings.ToLower(t)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, t)
	}
	return strings.Join(out, ";")
}

// Issue 是 GitHub Issue 的最小表示。
type Issue struct {
	Number      int    `json:"number"`
	Title       string `json:"title"`
	Body        string `json:"body"`
	State       string `json:"state"`
	PullRequest *struct {
		URL string `json:"url"`
	} `json:"pull_request"`
	Labels []struct {
		Name string `json:"name"`
	} `json:"labels"`
}

// IsPullRequest 判断该 Issue 条目是否其实是 Pull Request（GitHub issues 接口会同时返回 PR）。
func (i Issue) IsPullRequest() bool { return i.PullRequest != nil }

// HasLabel 判断是否带有指定标签（大小写不敏感）。
func (i Issue) HasLabel(name string) bool {
	if name == "" {
		return false
	}
	for _, l := range i.Labels {
		if strings.EqualFold(strings.TrimSpace(l.Name), name) {
			return true
		}
	}
	return false
}

// IsSubmission 判断 Issue 是否属于投稿：带指定标签，或标题以「[收录]」「【收录】」开头。
func (i Issue) IsSubmission(label string) bool {
	if i.IsPullRequest() {
		return false
	}
	if i.HasLabel(label) {
		return true
	}
	t := strings.TrimSpace(i.Title)
	return strings.HasPrefix(t, "[收录]") || strings.HasPrefix(t, "【收录】")
}

// FetchOptions 控制一次 GitHub Issue 拉取。
type FetchOptions struct {
	APIBase string // 默认 https://api.github.com
	Repo    string // owner/name
	Token   string // 可选，公开仓库只读也受限速影响
	Label   string // 投稿标签，默认 submission
	Limit   int    // 最多返回多少条匹配的投稿，默认 100
}

// FetchSubmissionIssues 拉取仓库的 open issues，并筛选出投稿类 Issue。
func FetchSubmissionIssues(ctx context.Context, client *http.Client, opts FetchOptions) ([]Issue, error) {
	if client == nil {
		client = &http.Client{}
	}
	base := strings.TrimRight(opts.APIBase, "/")
	if base == "" {
		base = "https://api.github.com"
	}
	repo := strings.Trim(strings.TrimSpace(opts.Repo), "/")
	if repo == "" || !strings.Contains(repo, "/") {
		return nil, fmt.Errorf("请用 -repo owner/name 指定仓库")
	}
	label := opts.Label
	if label == "" {
		label = "submission"
	}
	limit := opts.Limit
	if limit <= 0 {
		limit = 100
	}
	const perPage = 100
	var matched []Issue
	for page := 1; page <= 10 && len(matched) < limit; page++ {
		u := fmt.Sprintf("%s/repos/%s/issues?state=open&per_page=%d&page=%d&sort=created&direction=asc", base, repo, perPage, page)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
		req.Header.Set("User-Agent", "bloglist-submit/0.1")
		if opts.Token != "" {
			req.Header.Set("Authorization", "Bearer "+opts.Token)
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("请求 GitHub 失败: %w", err)
		}
		body, rerr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if rerr != nil {
			return nil, fmt.Errorf("读取 GitHub 响应失败: %w", rerr)
		}
		if resp.StatusCode != http.StatusOK {
			msg := strings.TrimSpace(string(body))
			if len(msg) > 300 {
				msg = msg[:300]
			}
			if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
				return nil, fmt.Errorf("GitHub API 返回 HTTP %d（可能触发限速，可设置 GITHUB_TOKEN 或 -token）: %s", resp.StatusCode, msg)
			}
			return nil, fmt.Errorf("GitHub API 返回 HTTP %d: %s", resp.StatusCode, msg)
		}
		var batch []Issue
		if err := json.Unmarshal(body, &batch); err != nil {
			return nil, fmt.Errorf("解析 GitHub 响应失败: %w", err)
		}
		for _, it := range batch {
			if it.IsSubmission(label) {
				matched = append(matched, it)
			}
		}
		if len(batch) < perPage {
			break
		}
	}
	if len(matched) > limit {
		matched = matched[:limit]
	}
	return matched, nil
}

// IssueURL 返回 Issue 的网页地址（用于 -repo 输出）。
func IssueURL(repo string, number int) string {
	return "https://github.com/" + strings.Trim(strings.TrimSpace(repo), "/") + "/issues/" + url.PathEscape(fmt.Sprint(number))
}

// ReplyOptions 控制一次 Issue 回复 / 关闭操作。
type ReplyOptions struct {
	APIBase string // 默认 https://api.github.com
	Repo    string // owner/name
	Token   string // 需要写权限的 GitHub Token
}

// ReplyAndCloseIssue 先在投稿 Issue 下发表审核结果评论，再关闭 Issue。
// 评论失败时不会关闭，避免投稿人看到静默关闭却没有说明。
func ReplyAndCloseIssue(ctx context.Context, client *http.Client, opts ReplyOptions, number int, comment string) error {
	if client == nil {
		client = &http.Client{}
	}
	base := strings.TrimRight(strings.TrimSpace(opts.APIBase), "/")
	if base == "" {
		base = "https://api.github.com"
	}
	repo := strings.Trim(strings.TrimSpace(opts.Repo), "/")
	if repo == "" || !strings.Contains(repo, "/") {
		return fmt.Errorf("请用 -repo owner/name 指定仓库")
	}
	if number <= 0 {
		return fmt.Errorf("无效的 Issue 编号: %d", number)
	}
	comment = strings.TrimSpace(comment)
	if comment == "" {
		return fmt.Errorf("回复内容不能为空")
	}
	issueURL := fmt.Sprintf("%s/repos/%s/issues/%d", base, repo, number)
	if err := githubWrite(ctx, client, opts.Token, http.MethodPost, issueURL+"/comments", map[string]string{"body": comment}); err != nil {
		return fmt.Errorf("评论 Issue #%d 失败: %w", number, err)
	}
	if err := githubWrite(ctx, client, opts.Token, http.MethodPatch, issueURL, map[string]string{"state": "closed"}); err != nil {
		return fmt.Errorf("已评论但关闭 Issue #%d 失败: %w", number, err)
	}
	return nil
}

// githubWrite 发送一个带 JSON 请求体的 GitHub 写操作，要求 2xx 响应。
func githubWrite(ctx context.Context, client *http.Client, token, method, u string, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, u, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "bloglist-submit/0.1")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("请求 GitHub 失败: %w", err)
	}
	respBody, rerr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	if rerr != nil {
		return fmt.Errorf("读取 GitHub 响应失败: %w", rerr)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(respBody))
		if len(msg) > 300 {
			msg = msg[:300]
		}
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return fmt.Errorf("GitHub API 返回 HTTP %d（需要带 repo 写权限的 GITHUB_TOKEN 或 -token）: %s", resp.StatusCode, msg)
		}
		return fmt.Errorf("GitHub API 返回 HTTP %d: %s", resp.StatusCode, msg)
	}
	return nil
}
