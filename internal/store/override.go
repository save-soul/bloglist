package store

import (
	"database/sql"
	"fmt"
	"strings"

	"bloglist/internal/model"
	"bloglist/internal/upstream"
)

// OverrideFields 列出允许的覆盖字段。
var OverrideFields = []string{"name", "tags", "feed", "hidden", "featured"}

// ValidOverrideField 判断字段名是否为受支持的覆盖字段。
func ValidOverrideField(field string) bool {
	for _, f := range OverrideFields {
		if f == field {
			return true
		}
	}
	return false
}

// normalizeOverrideValue 校验并规范化覆盖值。
func normalizeOverrideValue(field, value string) (string, error) {
	v := strings.TrimSpace(value)
	switch field {
	case "name":
		if v == "" {
			return "", fmt.Errorf("名称不能为空（清除覆盖请用 override clear）")
		}
		return v, nil
	case "tags":
		if v == "" {
			return "", fmt.Errorf("标签不能为空（清除覆盖请用 override clear）")
		}
		return v, nil
	case "feed":
		if v == "" {
			return "", fmt.Errorf("RSS 地址不能为空（清除覆盖请用 override clear）")
		}
		if !isHTTPURL(v) {
			return "", fmt.Errorf("RSS 地址必须以 http:// 或 https:// 开头")
		}
		return v, nil
	case "hidden":
		switch strings.ToLower(v) {
		case "1", "true", "yes", "on":
			return "1", nil
		case "0", "false", "no", "off":
			return "0", nil
		default:
			return "", fmt.Errorf("hidden 只接受 true / false")
		}
	case "featured":
		switch strings.ToLower(v) {
		case "1", "true", "yes", "on":
			return "1", nil
		case "0", "false", "no", "off":
			return "0", nil
		default:
			return "", fmt.Errorf("featured 只接受 true / false")
		}
	default:
		return "", fmt.Errorf("未知覆盖字段 %q（可用：%s）", field, strings.Join(OverrideFields, " / "))
	}
}

func (s *Store) blogIDByKey(urlKey string) (int64, string, error) {
	key := upstream.NormalizeURLKey(urlKey)
	if key == "" {
		return 0, "", fmt.Errorf("无效的域名或地址: %q", urlKey)
	}
	var id int64
	var name string
	err := s.db.QueryRow(`SELECT id, name FROM blogs WHERE url_key=?`, key).Scan(&id, &name)
	if err == sql.ErrNoRows {
		return 0, "", fmt.Errorf("未找到域名 %s 对应的博客", key)
	}
	return id, name, err
}

// SetOverride 设置（或覆盖）某博客的单个本地覆盖字段，返回博客 id 与规范化后的值。
func (s *Store) SetOverride(urlKey, field, value, now string) (blogID int64, normalized string, err error) {
	id, values, err := s.SetOverrides(urlKey, map[string]string{field: value}, now)
	if err != nil {
		return 0, "", err
	}
	return id, values[field], nil
}

// SetOverrides 原子地设置多个覆盖字段：全部校验通过后才写入，避免部分生效。
func (s *Store) SetOverrides(urlKey string, values map[string]string, now string) (blogID int64, normalized map[string]string, err error) {
	blogID, _, err = s.blogIDByKey(urlKey)
	if err != nil {
		return 0, nil, err
	}
	if len(values) == 0 {
		return 0, nil, fmt.Errorf("没有要修改的字段")
	}
	normalized = make(map[string]string, len(values))
	for field, value := range values {
		if !ValidOverrideField(field) {
			return 0, nil, fmt.Errorf("未知覆盖字段 %q（可用：%s）", field, strings.Join(OverrideFields, " / "))
		}
		v, verr := normalizeOverrideValue(field, value)
		if verr != nil {
			return 0, nil, verr
		}
		normalized[field] = v
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, nil, err
	}
	defer tx.Rollback()
	for field, value := range normalized {
		if _, err := tx.Exec(`INSERT INTO blog_overrides (blog_id, field, value, updated_at) VALUES (?, ?, ?, ?)
			ON CONFLICT(blog_id, field) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`,
			blogID, field, value, now); err != nil {
			return 0, nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, nil, err
	}
	return blogID, normalized, nil
}

// ClearOverride 清除某博客的覆盖字段；field 为 "all" 或空时清除全部。
func (s *Store) ClearOverride(urlKey, field, now string) (removed int64, err error) {
	blogID, _, err := s.blogIDByKey(urlKey)
	if err != nil {
		return 0, err
	}
	if field == "" || field == "all" {
		res, err := s.db.Exec(`DELETE FROM blog_overrides WHERE blog_id=?`, blogID)
		if err != nil {
			return 0, err
		}
		return res.RowsAffected()
	}
	if !ValidOverrideField(field) {
		return 0, fmt.Errorf("未知覆盖字段 %q（可用：%s / all）", field, strings.Join(OverrideFields, " / "))
	}
	res, err := s.db.Exec(`DELETE FROM blog_overrides WHERE blog_id=? AND field=?`, blogID, field)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ListOverrides 返回全部覆盖记录（含所属博客信息），按博客 id 与字段排序。
func (s *Store) ListOverrides() ([]model.Override, error) {
	rows, err := s.db.Query(`SELECT o.blog_id, b.url_key, b.name, o.field, o.value, o.updated_at
		FROM blog_overrides o JOIN blogs b ON b.id = o.blog_id
		ORDER BY o.blog_id, o.field`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Override
	for rows.Next() {
		var o model.Override
		if err := rows.Scan(&o.BlogID, &o.URLKey, &o.BlogName, &o.Field, &o.Value, &o.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}
