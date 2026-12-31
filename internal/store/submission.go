package store

import (
	"database/sql"
	"fmt"
	"strings"

	"bloglist/internal/model"
	"bloglist/internal/upstream"
)

const submissionColumns = `id, name, url, url_key, feed_url, tags, contact, note, status, issue_number, review_note, blog_id, created_at, reviewed_at`

// validateBlogFields 校验并归一化博客名称/地址/RSS，返回 url_key。
func validateBlogFields(name, rawURL, feedURL string) (string, error) {
	if strings.TrimSpace(name) == "" || strings.TrimSpace(rawURL) == "" {
		return "", fmt.Errorf("名称与地址不能为空")
	}
	if !isHTTPURL(rawURL) {
		return "", fmt.Errorf("地址必须以 http:// 或 https:// 开头")
	}
	if feedURL != "" && !isHTTPURL(feedURL) {
		return "", fmt.Errorf("RSS 地址必须以 http:// 或 https:// 开头")
	}
	key := upstream.NormalizeURLKey(rawURL)
	if key == "" {
		return "", fmt.Errorf("无法解析地址: %s", rawURL)
	}
	return key, nil
}

func isHTTPURL(raw string) bool {
	s := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
}

// CreateSubmission 记录一条待审核投稿。
// 幂等规则：同一 GitHub Issue 编号只导入一次；同一 url_key 已有待审核记录时不重复创建
// （若新记录带 Issue 编号且旧记录没有，则补记到旧记录上）。
func (s *Store) CreateSubmission(sub model.Submission, now string) (id int64, created bool, err error) {
	sub.Name = strings.TrimSpace(sub.Name)
	sub.URL = strings.TrimSpace(sub.URL)
	sub.FeedURL = strings.TrimSpace(sub.FeedURL)
	sub.Tags = strings.TrimSpace(sub.Tags)
	sub.Contact = strings.TrimSpace(sub.Contact)
	sub.Note = strings.TrimSpace(sub.Note)
	key, verr := validateBlogFields(sub.Name, sub.URL, sub.FeedURL)
	if verr != nil {
		return 0, false, verr
	}
	sub.URLKey = key

	if sub.IssueNumber > 0 {
		var existing int64
		qerr := s.db.QueryRow(`SELECT id FROM submissions WHERE issue_number=?`, sub.IssueNumber).Scan(&existing)
		if qerr == nil {
			return existing, false, nil
		}
		if qerr != sql.ErrNoRows {
			return 0, false, qerr
		}
	}

	var pendingID, pendingIssue int64
	qerr := s.db.QueryRow(`SELECT id, issue_number FROM submissions WHERE url_key=? AND status=? ORDER BY id LIMIT 1`, key, model.SubmissionPending).Scan(&pendingID, &pendingIssue)
	if qerr == nil {
		if sub.IssueNumber > 0 && pendingIssue == 0 {
			if _, uerr := s.db.Exec(`UPDATE submissions SET issue_number=? WHERE id=?`, sub.IssueNumber, pendingID); uerr != nil {
				return 0, false, uerr
			}
		}
		return pendingID, false, nil
	}
	if qerr != sql.ErrNoRows {
		return 0, false, qerr
	}

	res, err := s.db.Exec(`INSERT INTO submissions (name, url, url_key, feed_url, tags, contact, note, status, issue_number, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sub.Name, sub.URL, key, sub.FeedURL, sub.Tags, sub.Contact, sub.Note, model.SubmissionPending, sub.IssueNumber, now)
	if err != nil {
		return 0, false, err
	}
	id, err = res.LastInsertId()
	return id, true, err
}

// ListSubmissions 返回投稿列表。status 为空或 "all" 时返回全部；待审核优先、新的在前。
func (s *Store) ListSubmissions(status string) ([]model.Submission, error) {
	query := `SELECT ` + submissionColumns + ` FROM submissions`
	var args []any
	if status != "" && status != "all" {
		query += ` WHERE status = ?`
		args = append(args, status)
	}
	query += ` ORDER BY CASE status WHEN 'pending' THEN 0 ELSE 1 END, id DESC`
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Submission
	for rows.Next() {
		var sub model.Submission
		if err := rows.Scan(&sub.ID, &sub.Name, &sub.URL, &sub.URLKey, &sub.FeedURL, &sub.Tags, &sub.Contact, &sub.Note, &sub.Status, &sub.IssueNumber, &sub.ReviewNote, &sub.BlogID, &sub.CreatedAt, &sub.ReviewedAt); err != nil {
			return nil, err
		}
		out = append(out, sub)
	}
	return out, rows.Err()
}

type rowQuerier interface {
	QueryRow(query string, args ...any) *sql.Row
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanSubmission(row rowScanner) (model.Submission, error) {
	var sub model.Submission
	err := row.Scan(&sub.ID, &sub.Name, &sub.URL, &sub.URLKey, &sub.FeedURL, &sub.Tags, &sub.Contact, &sub.Note, &sub.Status, &sub.IssueNumber, &sub.ReviewNote, &sub.BlogID, &sub.CreatedAt, &sub.ReviewedAt)
	return sub, err
}

func loadSubmission(q rowQuerier, id int64) (model.Submission, error) {
	sub, err := scanSubmission(q.QueryRow(`SELECT `+submissionColumns+` FROM submissions WHERE id=?`, id))
	if err == sql.ErrNoRows {
		return sub, fmt.Errorf("投稿 #%d 不存在", id)
	}
	return sub, err
}

// GetSubmission 按 id 读取一条投稿（审核后用于获取关联的 Issue 编号）。
func (s *Store) GetSubmission(id int64) (model.Submission, error) {
	return loadSubmission(s.db, id)
}

// GetSubmissionByIssue 按 GitHub Issue 编号定位投稿（供 review approve / reject -issue 使用）。
func (s *Store) GetSubmissionByIssue(issue int64) (model.Submission, error) {
	if issue <= 0 {
		return model.Submission{}, fmt.Errorf("无效的 Issue 编号: %d", issue)
	}
	sub, err := scanSubmission(s.db.QueryRow(`SELECT `+submissionColumns+` FROM submissions WHERE issue_number=? ORDER BY id LIMIT 1`, issue))
	if err == sql.ErrNoRows {
		return sub, fmt.Errorf("没有找到与 Issue #%d 关联的投稿（请先运行 review pull 导入，或确认该 Issue 是投稿）", issue)
	}
	return sub, err
}

// ApproveSubmission 通过一条待审核投稿：域名不存在时新建 source=local 的博客，已存在则只关联。
func (s *Store) ApproveSubmission(id int64, now string) (blogID int64, createdBlog bool, err error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, false, err
	}
	defer tx.Rollback()

	sub, err := loadSubmission(tx, id)
	if err != nil {
		return 0, false, err
	}
	if sub.Status != model.SubmissionPending {
		return 0, false, fmt.Errorf("投稿 #%d 当前状态为 %s，不能重复审核", id, sub.Status)
	}
	name := strings.TrimSpace(sub.Name)
	rawURL := strings.TrimSpace(sub.URL)
	feedURL := strings.TrimSpace(sub.FeedURL)
	key, verr := validateBlogFields(name, rawURL, feedURL)
	if verr != nil {
		return 0, false, fmt.Errorf("投稿 #%d 字段无效: %w", id, verr)
	}

	var existing int64
	lerr := tx.QueryRow(`SELECT id FROM blogs WHERE url_key=?`, key).Scan(&existing)
	switch {
	case lerr == nil:
		blogID = existing
		createdBlog = false
	case lerr == sql.ErrNoRows:
		res, ierr := tx.Exec(`INSERT INTO blogs (url_key, name, url, feed_url, tags_raw, source, upstream_state, upstream_fail, first_seen, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, '', ?, ?)`,
			key, name, rawURL, feedURL, strings.TrimSpace(sub.Tags), model.SourceLocal, model.StateUnlisted, now, now)
		if ierr != nil {
			return 0, false, ierr
		}
		blogID, err = res.LastInsertId()
		if err != nil {
			return 0, false, err
		}
		createdBlog = true
	default:
		return 0, false, lerr
	}

	reviewNote := ""
	if !createdBlog {
		reviewNote = fmt.Sprintf("域名已存在（博客 #%d），未新建条目", blogID)
	}
	if _, err := tx.Exec(`UPDATE submissions SET status=?, reviewed_at=?, blog_id=?, review_note=? WHERE id=?`,
		model.SubmissionApproved, now, blogID, reviewNote, id); err != nil {
		return 0, false, err
	}
	if err := tx.Commit(); err != nil {
		return 0, false, err
	}
	return blogID, createdBlog, nil
}

// RejectSubmission 拒绝一条待审核投稿，必须填写原因。
func (s *Store) RejectSubmission(id int64, note, now string) error {
	note = strings.TrimSpace(note)
	if note == "" {
		return fmt.Errorf("请填写拒绝原因")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	sub, err := loadSubmission(tx, id)
	if err != nil {
		return err
	}
	if sub.Status != model.SubmissionPending {
		return fmt.Errorf("投稿 #%d 当前状态为 %s，不能重复审核", id, sub.Status)
	}
	if _, err := tx.Exec(`UPDATE submissions SET status=?, reviewed_at=?, review_note=? WHERE id=?`,
		model.SubmissionRejected, now, note, id); err != nil {
		return err
	}
	return tx.Commit()
}
