package store

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"bloglist/internal/model"
	"bloglist/internal/upstream"
)

// DueCrawlTargets 返回到期需要抓取的博客：有有效 feed 地址（本地 feed 覆盖优先）、属于活跃或本地收录
// （可选包含疑似失效）、未被隐藏，且从未抓取或 next_fetch_at 已到。
func (s *Store) DueCrawlTargets(now string, includeDead bool, limit int, only string) ([]model.CrawlTarget, error) {
	deadFlag := 0
	if includeDead {
		deadFlag = 1
	}
	lim := limit
	if lim <= 0 {
		lim = -1
	}
	rows, err := s.db.Query(`
		SELECT id, url_key, name, url, feed_url, etag, last_modified, upstream_state, fail_count, fail_since, next_fetch_at
		FROM (
			SELECT b.id, b.url_key, b.name, b.url,
			  COALESCE(NULLIF(TRIM((SELECT o.value FROM blog_overrides o WHERE o.blog_id=b.id AND o.field='feed')), ''), b.feed_url) AS feed_url,
			  b.etag, b.last_modified, b.source, b.upstream_state, b.fail_count, b.fail_since, b.next_fetch_at,
			  COALESCE((SELECT o.value FROM blog_overrides o WHERE o.blog_id=b.id AND o.field='hidden'), '0') AS hidden
			FROM blogs b
		)
		WHERE TRIM(feed_url) <> ''
		  AND LOWER(hidden) NOT IN ('1', 'true', 'yes', 'on')
		  AND (upstream_state = 'active' OR source = 'local' OR ? = 1)
		  AND (? = '' OR url_key = ?)
		  AND (next_fetch_at = '' OR next_fetch_at <= ?)
		ORDER BY CASE WHEN next_fetch_at = '' THEN 0 ELSE 1 END, next_fetch_at, id
		LIMIT ?`, deadFlag, only, only, now, lim)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.CrawlTarget
	for rows.Next() {
		var t model.CrawlTarget
		if err := rows.Scan(&t.ID, &t.URLKey, &t.Name, &t.URL, &t.FeedURL, &t.ETag, &t.LastModified, &t.State, &t.FailCount, &t.FailSince, &t.NextFetchAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// SaveCrawlSuccess 写入一次成功抓取（含 304）：插入新文章并重置失败计数、更新缓存头与下次抓取时间。
func (s *Store) SaveCrawlSuccess(id int64, now, etag, lastModified, nextFetchAt string, posts []model.Post) (int, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	inserted := 0
	for _, p := range posts {
		res, err := tx.Exec(`INSERT OR IGNORE INTO posts (blog_id, url_key, title, url, published_at, fetched_at) VALUES (?, ?, ?, ?, ?, ?)`,
			id, p.URLKey, p.Title, p.URL, p.PublishedAt, p.FetchedAt)
		if err != nil {
			return 0, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			inserted++
		}
	}
	if _, err := tx.Exec(`UPDATE blogs SET etag=?, last_modified=?, last_ok_at=?, last_crawl_at=?, fail_count=0, fail_since='', crawl_error='', next_fetch_at=? WHERE id=?`,
		etag, lastModified, now, now, nextFetchAt, id); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return inserted, nil
}

// SaveCrawlFailure 记录一次失败：累计失败次数、记录错误摘要并推迟下次抓取。
func (s *Store) SaveCrawlFailure(id int64, now, errMsg, failSince, nextFetchAt string) error {
	_, err := s.db.Exec(`UPDATE blogs SET crawl_error=?, fail_since=?, fail_count=fail_count+1, last_crawl_at=?, next_fetch_at=? WHERE id=?`,
		errMsg, failSince, now, nextFetchAt, id)
	return err
}

// LatestPostTime 返回某博客已入库文章中最新一条的发布时间（用于 304 时判断抓取频率）。
func (s *Store) LatestPostTime(blogID int64) (time.Time, error) {
	var v sql.NullString
	err := s.db.QueryRow(`SELECT MAX(NULLIF(published_at, '')) FROM posts WHERE blog_id=?`, blogID).Scan(&v)
	if err != nil || !v.Valid || v.String == "" {
		return time.Time{}, err
	}
	t, perr := time.Parse(time.RFC3339, v.String)
	if perr != nil {
		return time.Time{}, nil
	}
	return t, nil
}

// AllPosts 返回全部已抓取文章（供导出阶段排序、分页使用）。
func (s *Store) AllPosts() ([]model.Post, error) {
	rows, err := s.db.Query(`SELECT blog_id, url_key, title, url, published_at, fetched_at FROM posts ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Post
	for rows.Next() {
		var p model.Post
		if err := rows.Scan(&p.BlogID, &p.URLKey, &p.Title, &p.URL, &p.PublishedAt, &p.FetchedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// CrawlSummary 返回抓取概况：文章数、成功抓取过的博客数、最近抓取时间。
func (s *Store) CrawlSummary() (posts int, crawledBlogs int, lastCrawlAt string, err error) {
	if err = s.db.QueryRow(`SELECT COUNT(*) FROM posts`).Scan(&posts); err != nil {
		return
	}
	if err = s.db.QueryRow(`SELECT COUNT(*) FROM blogs WHERE last_ok_at <> ''`).Scan(&crawledBlogs); err != nil {
		return
	}
	var v sql.NullString
	err = s.db.QueryRow(`SELECT MAX(last_crawl_at) FROM blogs`).Scan(&v)
	lastCrawlAt = v.String
	return
}

// AddLocal 新增一条本地收录（source=local）。已存在相同域名的条目时返回其 id 且 created=false，不做修改。
func (s *Store) AddLocal(name, rawURL, feedURL, tags, now string) (id int64, created bool, err error) {
	name = strings.TrimSpace(name)
	rawURL = strings.TrimSpace(rawURL)
	feedURL = strings.TrimSpace(feedURL)
	tags = strings.TrimSpace(tags)
	if name == "" || rawURL == "" {
		return 0, false, fmt.Errorf("名称与地址不能为空")
	}
	if !strings.HasPrefix(strings.ToLower(rawURL), "http://") && !strings.HasPrefix(strings.ToLower(rawURL), "https://") {
		return 0, false, fmt.Errorf("地址必须以 http:// 或 https:// 开头")
	}
	if feedURL != "" && !strings.HasPrefix(strings.ToLower(feedURL), "http://") && !strings.HasPrefix(strings.ToLower(feedURL), "https://") {
		return 0, false, fmt.Errorf("RSS 地址必须以 http:// 或 https:// 开头")
	}
	key := upstream.NormalizeURLKey(rawURL)
	if key == "" {
		return 0, false, fmt.Errorf("无法解析地址: %s", rawURL)
	}
	var existing int64
	err = s.db.QueryRow(`SELECT id FROM blogs WHERE url_key=?`, key).Scan(&existing)
	if err == nil {
		return existing, false, nil
	}
	if err != sql.ErrNoRows {
		return 0, false, err
	}
	res, err := s.db.Exec(`INSERT INTO blogs (url_key, name, url, feed_url, tags_raw, source, upstream_state, upstream_fail, first_seen, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, '', ?, ?)`, key, name, rawURL, feedURL, tags, model.SourceLocal, model.StateUnlisted, now, now)
	if err != nil {
		return 0, false, err
	}
	id, err = res.LastInsertId()
	return id, true, err
}
