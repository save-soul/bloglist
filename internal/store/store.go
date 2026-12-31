// Package store 封装 SQLite：建表、快照记录、上游名单合并与查询。
package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"

	"bloglist/internal/model"
	"bloglist/internal/upstream"
)

const schema = `
CREATE TABLE IF NOT EXISTS blogs (
  id             INTEGER PRIMARY KEY AUTOINCREMENT,
  url_key        TEXT NOT NULL UNIQUE,
  name           TEXT NOT NULL,
  url            TEXT NOT NULL,
  feed_url       TEXT NOT NULL DEFAULT '',
  tags_raw       TEXT NOT NULL DEFAULT '',
  source         TEXT NOT NULL DEFAULT 'upstream',
  upstream_state TEXT NOT NULL DEFAULT 'unlisted',
  upstream_fail  TEXT NOT NULL DEFAULT '',
  first_seen     TEXT NOT NULL,
  updated_at     TEXT NOT NULL,
  etag           TEXT NOT NULL DEFAULT '',
  last_modified  TEXT NOT NULL DEFAULT '',
  last_ok_at     TEXT NOT NULL DEFAULT '',
  last_crawl_at  TEXT NOT NULL DEFAULT '',
  next_fetch_at  TEXT NOT NULL DEFAULT '',
  fail_count     INTEGER NOT NULL DEFAULT 0,
  fail_since     TEXT NOT NULL DEFAULT '',
  crawl_error    TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS blog_overrides (
  blog_id    INTEGER NOT NULL,
  field      TEXT NOT NULL,
  value      TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  PRIMARY KEY (blog_id, field)
);

CREATE TABLE IF NOT EXISTS upstream_snapshots (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  fetched_at  TEXT NOT NULL,
  csv_sha256  TEXT NOT NULL,
  readme_sha  TEXT NOT NULL,
  csv_path    TEXT NOT NULL,
  readme_path TEXT NOT NULL,
  total_rows  INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS posts (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  blog_id      INTEGER NOT NULL,
  url_key      TEXT NOT NULL,
  title        TEXT NOT NULL,
  url          TEXT NOT NULL,
  published_at TEXT NOT NULL DEFAULT '',
  fetched_at   TEXT NOT NULL,
  UNIQUE (blog_id, url_key)
);

CREATE TABLE IF NOT EXISTS submissions (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  name         TEXT NOT NULL,
  url          TEXT NOT NULL,
  url_key      TEXT NOT NULL DEFAULT '',
  feed_url     TEXT NOT NULL DEFAULT '',
  tags         TEXT NOT NULL DEFAULT '',
  contact      TEXT NOT NULL DEFAULT '',
  note         TEXT NOT NULL DEFAULT '',
  status       TEXT NOT NULL DEFAULT 'pending',
  issue_number INTEGER NOT NULL DEFAULT 0,
  review_note  TEXT NOT NULL DEFAULT '',
  blog_id      INTEGER NOT NULL DEFAULT 0,
  created_at   TEXT NOT NULL,
  reviewed_at  TEXT NOT NULL DEFAULT ''
);
`

// Store 包装一个 SQLite 连接。
type Store struct {
	db *sql.DB
}

// Open 打开（必要时创建）数据库并确保表结构存在。
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("创建数据目录失败: %w", err)
	}
	dsn := "file:" + filepath.ToSlash(path) + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("初始化表结构失败: %w", err)
	}
	if err := migrate(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("迁移表结构失败: %w", err)
	}
	return &Store{db: db}, nil
}

// migrate 为已有数据库补齐新增的抓取相关列（SQLite 的 ADD COLUMN 不支持 IF NOT EXISTS）。
func migrate(db *sql.DB) error {
	rows, err := db.Query(`PRAGMA table_info(blogs)`)
	if err != nil {
		return err
	}
	cols := map[string]bool{}
	for rows.Next() {
		var cid int
		var name, typ string
		var notnull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			rows.Close()
			return err
		}
		cols[name] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	alters := []struct{ name, ddl string }{
		{"etag", `ALTER TABLE blogs ADD COLUMN etag TEXT NOT NULL DEFAULT ''`},
		{"last_modified", `ALTER TABLE blogs ADD COLUMN last_modified TEXT NOT NULL DEFAULT ''`},
		{"last_ok_at", `ALTER TABLE blogs ADD COLUMN last_ok_at TEXT NOT NULL DEFAULT ''`},
		{"last_crawl_at", `ALTER TABLE blogs ADD COLUMN last_crawl_at TEXT NOT NULL DEFAULT ''`},
		{"next_fetch_at", `ALTER TABLE blogs ADD COLUMN next_fetch_at TEXT NOT NULL DEFAULT ''`},
		{"fail_count", `ALTER TABLE blogs ADD COLUMN fail_count INTEGER NOT NULL DEFAULT 0`},
		{"fail_since", `ALTER TABLE blogs ADD COLUMN fail_since TEXT NOT NULL DEFAULT ''`},
		{"crawl_error", `ALTER TABLE blogs ADD COLUMN crawl_error TEXT NOT NULL DEFAULT ''`},
	}
	for _, a := range alters {
		if cols[a.name] {
			continue
		}
		if _, err := db.Exec(a.ddl); err != nil {
			return err
		}
	}
	if _, err := db.Exec(`CREATE INDEX IF NOT EXISTS idx_posts_blog_time ON posts(blog_id, published_at)`); err != nil {
		return err
	}
	if err := migrateSubmissions(db); err != nil {
		return err
	}
	return nil
}

// migrateSubmissions 为旧版 submissions 表补齐审核流程所需列。
func migrateSubmissions(db *sql.DB) error {
	rows, err := db.Query(`PRAGMA table_info(submissions)`)
	if err != nil {
		return err
	}
	cols := map[string]bool{}
	for rows.Next() {
		var cid int
		var name, typ string
		var notnull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			rows.Close()
			return err
		}
		cols[name] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	alters := []struct{ name, ddl string }{
		{"url_key", `ALTER TABLE submissions ADD COLUMN url_key TEXT NOT NULL DEFAULT ''`},
		{"note", `ALTER TABLE submissions ADD COLUMN note TEXT NOT NULL DEFAULT ''`},
		{"issue_number", `ALTER TABLE submissions ADD COLUMN issue_number INTEGER NOT NULL DEFAULT 0`},
		{"review_note", `ALTER TABLE submissions ADD COLUMN review_note TEXT NOT NULL DEFAULT ''`},
		{"blog_id", `ALTER TABLE submissions ADD COLUMN blog_id INTEGER NOT NULL DEFAULT 0`},
	}
	for _, a := range alters {
		if cols[a.name] {
			continue
		}
		if _, err := db.Exec(a.ddl); err != nil {
			return err
		}
	}
	for _, q := range []string{
		`CREATE INDEX IF NOT EXISTS idx_submissions_status ON submissions(status)`,
		`CREATE INDEX IF NOT EXISTS idx_submissions_url_key ON submissions(url_key)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_submissions_issue ON submissions(issue_number) WHERE issue_number > 0`,
	} {
		if _, err := db.Exec(q); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) Close() error { return s.db.Close() }

// ApplyReport 汇总一次上游快照的合并结果。
type ApplyReport struct {
	Seen      int
	New       int
	Updated   int
	Unchanged int
	Removed   int
	Active    int
	Dead      int
	Unlisted  int
}

type existingRow struct {
	id     int64
	source string
	name   string
	url    string
	feed   string
	tags   string
	state  string
	fail   string
}

// Apply 把上游 CSv 行与 README 状态合并进 blogs 表。
// 规则：url_key 去重；source='local' 的行只更新上游状态；上游已删除的行标 removed 而不物理删除。
func (s *Store) Apply(rows []model.CSVRow, statuses map[string]model.UpstreamStatus, now string) (ApplyReport, error) {
	var rep ApplyReport
	tx, err := s.db.Begin()
	if err != nil {
		return rep, err
	}
	defer tx.Rollback()

	existing := map[string]existingRow{}
	r, err := tx.Query(`SELECT id, url_key, name, url, feed_url, tags_raw, source, upstream_state, upstream_fail FROM blogs`)
	if err != nil {
		return rep, err
	}
	for r.Next() {
		var e existingRow
		var key string
		if err := r.Scan(&e.id, &key, &e.name, &e.url, &e.feed, &e.tags, &e.source, &e.state, &e.fail); err != nil {
			r.Close()
			return rep, err
		}
		existing[key] = e
	}
	r.Close()
	if err := r.Err(); err != nil {
		return rep, err
	}

	seen := map[string]struct{}{}
	for _, row := range rows {
		key := upstream.NormalizeURLKey(row.URL)
		if key == "" {
			continue
		}
		seen[key] = struct{}{}
		rep.Seen++
		st, ok := statuses[key]
		if !ok {
			st = model.UpstreamStatus{State: model.StateUnlisted}
		}
		switch st.State {
		case model.StateActive:
			rep.Active++
		case model.StateDead:
			rep.Dead++
		default:
			rep.Unlisted++
		}
		old, exists := existing[key]
		if !exists {
			_, err := tx.Exec(`INSERT INTO blogs (url_key, name, url, feed_url, tags_raw, source, upstream_state, upstream_fail, first_seen, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				key, row.Name, row.URL, row.Feed, row.Tags, model.SourceUpstream, st.State, st.FailReason, now, now)
			if err != nil {
				return rep, fmt.Errorf("插入 %s 失败: %w", key, err)
			}
			rep.New++
			continue
		}
		if old.source == model.SourceLocal {
			if old.state != st.State || old.fail != st.FailReason {
				if _, err := tx.Exec(`UPDATE blogs SET upstream_state=?, upstream_fail=?, updated_at=? WHERE id=?`,
					st.State, st.FailReason, now, old.id); err != nil {
					return rep, err
				}
				rep.Updated++
			} else {
				rep.Unchanged++
			}
			continue
		}
		if old.name != row.Name || old.url != row.URL || old.feed != row.Feed || old.tags != row.Tags || old.state != st.State || old.fail != st.FailReason {
			if _, err := tx.Exec(`UPDATE blogs SET name=?, url=?, feed_url=?, tags_raw=?, upstream_state=?, upstream_fail=?, updated_at=? WHERE id=?`,
				row.Name, row.URL, row.Feed, row.Tags, st.State, st.FailReason, now, old.id); err != nil {
				return rep, err
			}
			rep.Updated++
		} else {
			rep.Unchanged++
		}
	}

	// 曾经在上游、如今已不在 CSV 中的行：标 removed，不物理删除。
	for key, old := range existing {
		if old.source != model.SourceUpstream || old.state == model.StateRemoved {
			continue
		}
		if _, ok := seen[key]; ok {
			continue
		}
		if _, err := tx.Exec(`UPDATE blogs SET upstream_state=?, updated_at=? WHERE id=?`, model.StateRemoved, now, old.id); err != nil {
			return rep, err
		}
		rep.Removed++
	}
	return rep, tx.Commit()
}

// ListBlogs 返回全部博客（含本地覆盖层）。
func (s *Store) ListBlogs() ([]model.Blog, error) {
	rows, err := s.db.Query(`
		SELECT b.id, b.url_key, b.name, b.url, b.feed_url, b.tags_raw, b.source, b.upstream_state, b.upstream_fail, b.first_seen, b.updated_at, b.last_ok_at, b.crawl_error,
		  COALESCE((SELECT value FROM blog_overrides o WHERE o.blog_id=b.id AND o.field='name'), ''),
		  COALESCE((SELECT value FROM blog_overrides o WHERE o.blog_id=b.id AND o.field='tags'), ''),
		  COALESCE((SELECT value FROM blog_overrides o WHERE o.blog_id=b.id AND o.field='feed'), ''),
		  COALESCE((SELECT value FROM blog_overrides o WHERE o.blog_id=b.id AND o.field='hidden'), '0'),
		  COALESCE((SELECT value FROM blog_overrides o WHERE o.blog_id=b.id AND o.field='featured'), '0')
		FROM blogs b ORDER BY b.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Blog
	for rows.Next() {
		var b model.Blog
		var hidden, featured string
		if err := rows.Scan(&b.ID, &b.URLKey, &b.Name, &b.URL, &b.FeedURL, &b.TagsRaw, &b.Source, &b.UpstreamState, &b.FailReason, &b.FirstSeen, &b.UpdatedAt, &b.LastOkAt, &b.CrawlError,
			&b.OverrideName, &b.OverrideTags, &b.OverrideFeed, &hidden, &featured); err != nil {
			return nil, err
		}
		b.Hidden = hidden == "1" || strings.EqualFold(hidden, "true")
		b.Featured = featured == "1" || strings.EqualFold(featured, "true")
		out = append(out, b)
	}
	return out, rows.Err()
}

// LastSnapshot 返回最近一次记录的上游快照指纹；没有记录时 ok=false。
func (s *Store) LastSnapshot() (csvSHA, readmeSHA string, ok bool) {
	err := s.db.QueryRow(`SELECT csv_sha256, readme_sha FROM upstream_snapshots ORDER BY id DESC LIMIT 1`).Scan(&csvSHA, &readmeSHA)
	return csvSHA, readmeSHA, err == nil
}

// RecordSnapshot 写入一条上游快照记录。
func (s *Store) RecordSnapshot(fetchedAt, csvSHA, readmeSHA, csvPath, readmePath string, totalRows int) error {
	_, err := s.db.Exec(`INSERT INTO upstream_snapshots (fetched_at, csv_sha256, readme_sha, csv_path, readme_path, total_rows) VALUES (?, ?, ?, ?, ?, ?)`,
		fetchedAt, csvSHA, readmeSHA, csvPath, readmePath, totalRows)
	return err
}

// Summary 是数据库现状的简要统计。
type Summary struct {
	Total       int
	Active      int
	Dead        int
	Unlisted    int
	Removed     int
	Local       int
	Posts       int
	Submissions int
	PendingSubs int
}

// Stats 统计博客与附属表数量。
func (s *Store) Stats() (Summary, error) {
	var sum Summary
	err := s.db.QueryRow(`SELECT COUNT(*),
		COALESCE(SUM(upstream_state='active'),0),
		COALESCE(SUM(upstream_state='dead'),0),
		COALESCE(SUM(upstream_state='unlisted'),0),
		COALESCE(SUM(upstream_state='removed'),0),
		COALESCE(SUM(source='local'),0)
		FROM blogs`).Scan(&sum.Total, &sum.Active, &sum.Dead, &sum.Unlisted, &sum.Removed, &sum.Local)
	if err != nil {
		return sum, err
	}
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM posts`).Scan(&sum.Posts)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM submissions`).Scan(&sum.Submissions)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM submissions WHERE status=?`, model.SubmissionPending).Scan(&sum.PendingSubs)
	return sum, nil
}
