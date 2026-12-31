package feed

import (
	"strings"
	"testing"
	"time"

	"golang.org/x/text/encoding/simplifiedchinese"
)

func TestParseRSS(t *testing.T) {
	doc := `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel>
<title>例子博客</title><link>https://example.com</link>
<item>
  <title>第一篇 &amp; 你好</title>
  <link>https://example.com/1</link>
  <guid>https://example.com/1</guid>
  <pubDate>Mon, 30 Dec 2026 08:00:00 +0800</pubDate>
</item>
<item>
  <title>第二篇</title>
  <link>https://example.com/2</link>
  <pubDate>2026-12-29 10:00:00</pubDate>
</item>
</channel></rss>`
	items, err := Parse([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("want 2 items, got %d", len(items))
	}
	if items[0].Link != "https://example.com/1" || !strings.Contains(items[0].Title, "&") {
		t.Errorf("item0 = %+v", items[0])
	}
	want := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	if !items[0].Published.Equal(want) {
		t.Errorf("pubDate = %v, want %v", items[0].Published, want)
	}
	if items[1].Published.IsZero() {
		t.Errorf("second date layout not parsed")
	}
}

func TestParseAtom(t *testing.T) {
	doc := `<feed xmlns="http://www.w3.org/2005/Atom">
<title>Atom 博客</title>
<entry>
  <title>Hello</title>
  <link rel="alternate" href="https://a.example/post/1"/>
  <link rel="replies" href="https://a.example/post/1/comments"/>
  <id>tag:a.example,2026:1</id>
  <published>2026-12-30T12:00:00+08:00</published>
</entry>
</feed>`
	items, err := Parse([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("want 1, got %d", len(items))
	}
	if items[0].Link != "https://a.example/post/1" || items[0].GUID != "tag:a.example,2026:1" {
		t.Errorf("item = %+v", items[0])
	}
	if got := items[0].Published.UTC().Format(time.RFC3339); got != "2026-12-30T04:00:00Z" {
		t.Errorf("published = %s", got)
	}
}

func TestParseRDF(t *testing.T) {
	doc := `<?xml version="1.0"?>
<rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#" xmlns="http://purl.org/rss/1.0/" xmlns:dc="http://purl.org/dc/elements/1.1/">
<channel rdf:about="https://b.example"><title>B</title></channel>
<item rdf:about="https://b.example/x">
  <title>RDF 文章</title>
  <link>https://b.example/x</link>
  <dc:date>2026-12-28T09:30:00+08:00</dc:date>
</item>
</rdf:RDF>`
	items, err := Parse([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Link != "https://b.example/x" || items[0].Published.IsZero() {
		t.Fatalf("items = %+v", items)
	}
}

func TestParseGBK(t *testing.T) {
	doc := `<?xml version="1.0" encoding="GBK"?><rss version="2.0"><channel><item><title>中文标题</title><link>https://c.example/1</link></item></channel></rss>`
	gbk, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	items, err := Parse(gbk)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Title != "中文标题" {
		t.Fatalf("items = %+v", items)
	}
}

func TestParseStripsIllegalControlChars(t *testing.T) {
	doc := "<rss version=\"2.0\"><channel><item><title>A" + string(rune(0x1D)) + "B</title><link>https://x.example/1</link></item></channel></rss>"
	items, err := Parse([]byte(doc))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(items) != 1 || items[0].Title != "A B" {
		t.Fatalf("items = %+v", items)
	}
}

func TestParseRejectsHTML(t *testing.T) {
	if _, err := Parse([]byte(`<html><body>Just a moment...</body></html>`)); err == nil {
		t.Fatal("expected error for HTML document")
	}
	if _, err := Parse(nil); err == nil {
		t.Fatal("expected error for empty document")
	}
}
