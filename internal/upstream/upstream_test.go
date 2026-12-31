package upstream

import "testing"

func TestParseCSVWithBOMAndSpacedHeader(t *testing.T) {
	input := "\xEF\xBB\xBFIntroduction, Address, RSS feed, tags\r\n" +
		"Alpha, https://www.alpha.example, https://alpha.example/feed, 编程; 生活 \r\n" +
		"Alpha again, https://alpha.example/, https://alpha.example/feed, 编程\r\n" +
		"Beta, https://beta.example, None, 随笔;编程\r\n" +
		"Bad, not-a-url, x, y\r\n"
	rows, dups, err := ParseCSV([]byte(input))
	if err != nil {
		t.Fatalf("ParseCSV: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("want 2 rows, got %d: %+v", len(rows), rows)
	}
	if dups != 1 {
		t.Errorf("want 1 duplicate, got %d", dups)
	}
	if rows[0].Name != "Alpha" || rows[0].URL != "https://www.alpha.example" {
		t.Errorf("unexpected first row: %+v", rows[0])
	}
	if rows[1].Feed != "" {
		t.Errorf("None feed should become empty, got %q", rows[1].Feed)
	}
	if got := SplitTags(rows[1].Tags); len(got) != 2 || got[0] != "随笔" || got[1] != "编程" {
		t.Errorf("SplitTags = %v", got)
	}
}

func TestNormalizeURLKey(t *testing.T) {
	cases := map[string]string{
		"https://www.Example.com/blog/": "example.com",
		"http://example.com":            "example.com",
		"example.com/path":              "example.com",
		"":                              "",
	}
	for in, want := range cases {
		if got := NormalizeURLKey(in); got != want {
			t.Errorf("NormalizeURLKey(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseReadme(t *testing.T) {
	readme := "# 标题\n\n## 博客列表\n\n" +
		"| RSS feed | Introduction | Address | tags |\n" +
		"| --- | --- | --- | --- |\n" +
		"| [Feed](https://a.example/feed) | Alpha | https://www.a.example/ | 编程 |\n" +
		"| None | Beta | https://b.example | 随笔 |\n" +
		"\n### 疑似失效\n\n" +
		"以下 2 个博客的 RSS 持续抓取失败\n\n" +
		"<details>\n\n| Introduction | Address | 失败原因 |\n| --- | --- | --- |\n" +
		"| Gamma | https://c.example | HTTP 404 |\n\n</details>\n"
	got := ParseReadme([]byte(readme))
	if len(got) != 3 {
		t.Fatalf("want 3 statuses, got %d: %+v", len(got), got)
	}
	if got["a.example"].State != "active" {
		t.Errorf("a.example = %+v", got["a.example"])
	}
	if got["b.example"].State != "active" {
		t.Errorf("b.example = %+v", got["b.example"])
	}
	if s := got["c.example"]; s.State != "dead" || s.FailReason != "HTTP 404" {
		t.Errorf("c.example = %+v", s)
	}
}
