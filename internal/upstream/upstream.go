// Package upstream 负责拉取并解析上游 timqian/chinese-independent-blogs
// 的 blogs-original.csv 与 README.md。
package upstream

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"bloglist/internal/model"
)

const (
	CSVURL    = "https://raw.githubusercontent.com/timqian/chinese-independent-blogs/master/blogs-original.csv"
	ReadmeURL = "https://raw.githubusercontent.com/timqian/chinese-independent-blogs/master/README.md"
	UserAgent = "bloglist-sync/0.1 (personal blog directory; +https://github.com/timqian/chinese-independent-blogs)"
)

// Fetch 下载上游文件，带超时与自定义 UA。
func Fetch(ctx context.Context, client *http.Client, rawURL string) ([]byte, error) {
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求 %s 失败: %w", rawURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("请求 %s 返回 HTTP %d", rawURL, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, fmt.Errorf("读取 %s 响应失败: %w", rawURL, err)
	}
	return data, nil
}

// NormalizeURLKey 将博客地址归一化为去重键：域名小写并去掉前导 www.。
func NormalizeURLKey(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return strings.ToLower(strings.TrimRight(s, "/"))
	}
	host := strings.ToLower(u.Hostname())
	host = strings.TrimPrefix(host, "www.")
	return host
}

// SplitTags 拆分以分号分隔的标签，去除空白并按大小写不敏感去重，保留首次出现的写法。
func SplitTags(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ';' || r == '；'
	})
	seen := make(map[string]struct{}, len(parts))
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		t := strings.TrimSpace(p)
		if t == "" {
			continue
		}
		k := strings.ToLower(t)
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, t)
	}
	return out
}

// ParseCSV 解析 blogs-original.csv。上游表头带前导空格，且可能有 BOM/CRLF，这里统一容错。
// 返回按出现顺序去重后的行，以及被跳过的重复行数量。
func ParseCSV(data []byte) (rows []model.CSVRow, duplicates int, err error) {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	records, err := r.ReadAll()
	if err != nil {
		return nil, 0, fmt.Errorf("解析 CSV 失败: %w", err)
	}
	if len(records) == 0 {
		return nil, 0, fmt.Errorf("CSV 为空")
	}
	idx := map[string]int{}
	for i, h := range records[0] {
		idx[strings.ToLower(strings.TrimSpace(h))] = i
	}
	for _, need := range []string{"introduction", "address", "rss feed", "tags"} {
		if _, ok := idx[need]; !ok {
			return nil, 0, fmt.Errorf("CSV 缺少列 %q，实际表头: %v", need, records[0])
		}
	}
	cell := func(rec []string, name string) string {
		i := idx[name]
		if i >= len(rec) {
			return ""
		}
		return strings.TrimSpace(rec[i])
	}
	seen := map[string]struct{}{}
	for _, rec := range records[1:] {
		row := model.CSVRow{
			Name: cell(rec, "introduction"),
			URL:  cell(rec, "address"),
			Feed: cell(rec, "rss feed"),
			Tags: cell(rec, "tags"),
		}
		if row.URL == "" || row.Name == "" {
			continue
		}
		if !strings.HasPrefix(strings.ToLower(row.URL), "http") {
			continue
		}
		if strings.EqualFold(row.Feed, "none") {
			row.Feed = ""
		}
		key := NormalizeURLKey(row.URL)
		if key == "" {
			continue
		}
		if _, ok := seen[key]; ok {
			duplicates++
			continue
		}
		seen[key] = struct{}{}
		rows = append(rows, row)
	}
	return rows, duplicates, nil
}

var feedLinkRe = regexp.MustCompile(`\]\((https?://[^)\s]+)\)`)

// ParseReadme 解析 README 中的「博客列表」（活跃）与「疑似失效」两张表，返回 url_key → 状态。
func ParseReadme(data []byte) map[string]model.UpstreamStatus {
	txt := string(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}))
	txt = strings.ReplaceAll(txt, "\r\n", "\n")

	activePart, deadPart, _ := strings.Cut(txt, "### 疑似失效")
	out := map[string]model.UpstreamStatus{}

	// 活跃表：| RSS feed | Introduction | Address | tags |
	for _, cols := range tableRows(activePart) {
		if len(cols) < 3 || strings.HasPrefix(cols[0], "RSS feed") {
			continue
		}
		key := NormalizeURLKey(cols[2])
		if key == "" || !strings.HasPrefix(strings.ToLower(cols[2]), "http") {
			continue
		}
		out[key] = model.UpstreamStatus{State: model.StateActive}
	}

	// 失效表：| Introduction | Address | 失败原因 |
	for _, cols := range tableRows(deadPart) {
		if len(cols) < 3 || strings.HasPrefix(cols[0], "Introduction") {
			continue
		}
		key := NormalizeURLKey(cols[1])
		if key == "" || !strings.HasPrefix(strings.ToLower(cols[1]), "http") {
			continue
		}
		out[key] = model.UpstreamStatus{State: model.StateDead, FailReason: cols[2]}
	}
	return out
}

// tableRows 从 markdown 片段中取出所有表格行并拆列，跳过表头分隔行。
func tableRows(section string) [][]string {
	var rows [][]string
	for _, line := range strings.Split(section, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "|") {
			continue
		}
		if isSeparator(line) {
			continue
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		rows = append(rows, cells)
	}
	return rows
}

func isSeparator(line string) bool {
	for _, r := range strings.Trim(line, "| ") {
		if r != '-' && r != ':' && r != ' ' {
			return false
		}
	}
	return true
}

// ReadmeFeed 从活跃表的 RSS feed 单元格（如 "[Feed](https://...)" 或 "None"）中取 feed 地址。
func ReadmeFeed(cell string) string {
	if m := feedLinkRe.FindStringSubmatch(cell); len(m) == 2 {
		return m[1]
	}
	return ""
}
