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

// CrawlTarget 是一次抓取任务的输入：到期且需要抓取的博客及其缓存字段。
type CrawlTarget struct {
	ID           int64
	URLKey       string
	Name         string
	URL          string
	FeedURL      string
	ETag         string
	LastModified string
	State        string
	FailCount    int
	FailSince    string
	NextFetchAt  string
}

// Post 是 posts 表的一行（从 RSS/Atom 解析出的文章条目）。
type Post struct {
	BlogID      int64
	URLKey      string // 条目去重键：guid 或链接的哈希
	Title       string
	URL         string
	PublishedAt string // RFC3339 UTC；无法解析时为空
	FetchedAt   string // RFC3339 UTC
}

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
	LastOkAt      string
	CrawlError    string

	// 本地覆盖层（blog_overrides）
	OverrideName string
	OverrideTags string
	OverrideFeed string
	Hidden       bool
	Featured     bool
}

// 投稿状态。
const (
	SubmissionPending  = "pending"
	SubmissionApproved = "approved"
	SubmissionRejected = "rejected"
)

// Submission 是 submissions 表的一行：待审核的收录申请。
type Submission struct {
	ID          int64
	Name        string
	URL         string
	URLKey      string
	FeedURL     string
	Tags        string
	Contact     string
	Note        string
	Status      string
	IssueNumber int64
	ReviewNote  string
	BlogID      int64
	CreatedAt   string
	ReviewedAt  string
}

// Override 是一条本地覆盖记录（关联博客信息便于展示）。
type Override struct {
	BlogID    int64
	URLKey    string
	BlogName  string
	Field     string
	Value     string
	UpdatedAt string
}
