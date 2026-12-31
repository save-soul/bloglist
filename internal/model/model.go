// Package model 定义跨包共享的数据结构。
package model

// 博客来源。
const (
	SourceUpstream = "upstream"
	SourceLocal    = "local"
)

// 上游状态（来自上游 README 的活跃/疑似失效分组，或由同步过程推断）。
const (
	StateActive   = "active"   // 上游 README 活跃列表
	StateDead     = "dead"     // 上游 README「疑似失效」
	StateUnlisted = "unlisted" // 在 CSV 里但不在 README 任一列表
	StateRemoved  = "removed"  // 曾经收录、如今在上游 CSV 中已不存在
)

// CSVRow 是上游 blogs-original.csv 的一行。
type CSVRow struct {
	Name string
	URL  string
	Feed string
	Tags string
}

// UpstreamStatus 是从上游 README 解析出的单个博客状态。
type UpstreamStatus struct {
	State      string
	FailReason string
}

// Blog 是 blogs 表的一行，附带本地 override 后的结果。
type Blog struct {
	ID            int64
	URLKey        string
	Name          string
	URL           string
	FeedURL       string
	TagsRaw       string
	Source        string
	UpstreamState string
	FailReason    string
	FirstSeen     string
	UpdatedAt     string

	// 本地覆盖层（blog_overrides）
	OverrideName string
	OverrideTags string
	Hidden       bool
}
