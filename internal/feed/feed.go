// Package feed 解析 RSS 2.0 / Atom / RDF(RSS 1.0) 订阅源，只取抓取目录需要的字段。
package feed

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strings"
	"time"

	"golang.org/x/net/html/charset"
)

// Item 是从订阅源中解析出的一篇文章条目。
type Item struct {
	Title     string
	Link      string
	GUID      string
	Published time.Time // 零值表示未提供或无法解析
}

type rawLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
	Text string `xml:",chardata"`
}

type rawItem struct {
	Title     string    `xml:"title"`
	Links     []rawLink `xml:"link"`
	GUID      string    `xml:"guid"`
	ID        string    `xml:"id"`
	PubDate   string    `xml:"pubDate"`
	Published string    `xml:"published"`
	Updated   string    `xml:"updated"`
	Date      string    `xml:"date"`
	About     string    `xml:"about,attr"`
}

// Parse 解析订阅源内容。根元素必须是 rss / RDF / feed，否则返回错误。
func Parse(data []byte) ([]Item, error) {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	data = sanitizeControl(data)
	data = bytes.TrimSpace(data)
	if len(data) == 0 {
		return nil, fmt.Errorf("空响应")
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false
	dec.CharsetReader = charset.NewReaderLabel
	dec.Entity = xml.HTMLEntity

	rootSeen := false
	var items []Item
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("XML 解析失败: %w", err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		local := strings.ToLower(se.Name.Local)
		if !rootSeen {
			rootSeen = true
			if local != "rss" && local != "rdf" && local != "feed" {
				return nil, fmt.Errorf("不是 RSS/Atom 文档（根元素 %q）", se.Name.Local)
			}
			if local == "rss" || local == "rdf" {
				// 继续向下找 item
			}
			continue
		}
		if local != "item" && local != "entry" {
			continue
		}
		var raw rawItem
		if err := dec.DecodeElement(&raw, &se); err != nil {
			return nil, fmt.Errorf("条目解析失败: %w", err)
		}
		it := convert(raw, local == "entry")
		if it.Link == "" && it.GUID == "" {
			continue
		}
		items = append(items, it)
	}
	if !rootSeen {
		return nil, fmt.Errorf("空文档")
	}
	return items, nil
}

// sanitizeControl 把 XML 1.0 不允许出现的控制字符替换为空格，避免个别源里的脏字符导致整份解析失败。
func sanitizeControl(data []byte) []byte {
	need := false
	for _, b := range data {
		if b < 0x20 && b != '\t' && b != '\n' && b != '\r' {
			need = true
			break
		}
	}
	if !need {
		return data
	}
	out := make([]byte, len(data))
	copy(out, data)
	for i, b := range out {
		if b < 0x20 && b != '\t' && b != '\n' && b != '\r' {
			out[i] = ' '
		}
	}
	return out
}

func convert(raw rawItem, atom bool) Item {
	it := Item{
		Title: collapseSpace(raw.Title),
		GUID:  strings.TrimSpace(raw.GUID),
	}
	if it.GUID == "" {
		it.GUID = strings.TrimSpace(raw.ID)
	}
	if it.GUID == "" {
		it.GUID = strings.TrimSpace(raw.About)
	}

	if atom {
		for _, l := range raw.Links {
			href := strings.TrimSpace(l.Href)
			if href == "" {
				continue
			}
			rel := strings.ToLower(strings.TrimSpace(l.Rel))
			if rel == "" || rel == "alternate" {
				it.Link = href
				break
			}
			if it.Link == "" {
				it.Link = href
			}
		}
	} else {
		for _, l := range raw.Links {
			if t := strings.TrimSpace(l.Text); t != "" {
				it.Link = t
				break
			}
			if h := strings.TrimSpace(l.Href); h != "" {
				it.Link = h
				break
			}
		}
	}

	for _, cand := range []string{raw.PubDate, raw.Published, raw.Updated, raw.Date} {
		if t, ok := parseTime(cand); ok {
			it.Published = t
			break
		}
	}
	return it
}

var timeLayouts = []string{
	time.RFC3339Nano,
	time.RFC3339,
	"2006-01-02T15:04:05Z0700",
	"2006-01-02T15:04:05",
	"2006-01-02 15:04:05Z07:00",
	"2006-01-02 15:04:05-0700",
	"2006-01-02 15:04:05",
	time.RFC1123Z,
	time.RFC1123,
	time.RFC822Z,
	time.RFC822,
	time.RFC850,
	"Mon, 2 Jan 2006 15:04:05 MST",
	"Mon, 2 Jan 2006 15:04:05 -0700",
	"Mon, 2 Jan 2006 15:04 -0700",
	"02 Jan 2006 15:04:05 MST",
	"02 Jan 2006 15:04:05 -0700",
	"2006-01-02",
}

func parseTime(s string) (time.Time, bool) {
	s = collapseSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	s = strings.ReplaceAll(s, " +0000", " GMT")
	for _, layout := range timeLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

func collapseSpace(s string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
}
