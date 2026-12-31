package store

import (
	"path/filepath"
	"strings"
	"testing"

	"bloglist/internal/model"
)

func TestSubmissionWorkflow(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "sub.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()

	now := "2026-12-31T12:00:00Z"
	if _, err := s.Apply([]model.CSVRow{{Name: "Alpha", URL: "https://alpha.example", Feed: "https://alpha.example/feed"}},
		map[string]model.UpstreamStatus{"alpha.example": {State: model.StateActive}}, now); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	// 新增域名：首次创建成功，重复 pending 同域名不重复创建。
	id, created, err := s.CreateSubmission(model.Submission{Name: "我的博客", URL: "https://www.myblog.example/", FeedURL: "https://myblog.example/feed", Tags: "生活;随笔", Contact: "me@example.com"}, now)
	if err != nil || !created || id == 0 {
		t.Fatalf("CreateSubmission: id=%d created=%v err=%v", id, created, err)
	}
	dupID, createdAgain, err := s.CreateSubmission(model.Submission{Name: "另一个名字", URL: "https://myblog.example"}, now)
	if err != nil || createdAgain || dupID != id {
		t.Fatalf("重复域名应返回已有投稿: id=%d created=%v err=%v", dupID, createdAgain, err)
	}

	// Issue 编号幂等，并补记到已有 pending 记录上。
	issueID, createdIssue, err := s.CreateSubmission(model.Submission{Name: "GitHub 投稿", URL: "https://github.example", IssueNumber: 42}, now)
	if err != nil || !createdIssue {
		t.Fatalf("issue 投稿创建失败: id=%d created=%v err=%v", issueID, createdIssue, err)
	}
	againID, createdAgain, err := s.CreateSubmission(model.Submission{Name: "GitHub 投稿", URL: "https://github.example", IssueNumber: 42}, now)
	if err != nil || createdAgain || againID != issueID {
		t.Fatalf("同一 issue 不应重复导入: id=%d created=%v err=%v", againID, createdAgain, err)
	}
	// 先有手动提交（无 issue 编号），后从 issue 导入同域名：不新建，但把 issue 编号补到旧记录。
	manualID, _, err := s.CreateSubmission(model.Submission{Name: "先手动", URL: "https://late.example"}, now)
	if err != nil {
		t.Fatalf("manual submit: %v", err)
	}
	linkedID, createdLinked, err := s.CreateSubmission(model.Submission{Name: "后来 issue", URL: "https://late.example", IssueNumber: 77}, now)
	if err != nil || createdLinked || linkedID != manualID {
		t.Fatalf("同域名 issue 应合并到已有投稿: id=%d created=%v err=%v", linkedID, createdLinked, err)
	}
	subs, err := s.ListSubmissions("all")
	if err != nil {
		t.Fatalf("ListSubmissions: %v", err)
	}
	issueSeen := map[int64]int64{}
	for _, sub := range subs {
		issueSeen[sub.ID] = sub.IssueNumber
	}
	if issueSeen[manualID] != 77 {
		t.Errorf("应把 issue 编号补记到旧投稿，实际 %d", issueSeen[manualID])
	}

	// 通过新域名投稿 → 新建 source=local 博客。
	blogID, createdBlog, err := s.ApproveSubmission(id, now)
	if err != nil || !createdBlog || blogID == 0 {
		t.Fatalf("ApproveSubmission: blogID=%d created=%v err=%v", blogID, createdBlog, err)
	}
	blogs, _ := s.ListBlogs()
	var local model.Blog
	for _, b := range blogs {
		if b.ID == blogID {
			local = b
		}
	}
	if local.URLKey != "myblog.example" || local.Source != model.SourceLocal || local.UpstreamState != model.StateUnlisted || local.TagsRaw != "生活;随笔" || local.FeedURL != "https://myblog.example/feed" {
		t.Errorf("通过投稿后新建的博客字段不符: %+v", local)
	}
	if _, _, err := s.ApproveSubmission(id, now); err == nil || !strings.Contains(err.Error(), "不能重复审核") {
		t.Errorf("重复通过应报错，实际 %v", err)
	}

	// 通过已存在域名（上游 Alpha）的投稿 → 只关联，不新建。
	existingSubID, _, err := s.CreateSubmission(model.Submission{Name: "Alpha 投稿", URL: "https://alpha.example"}, now)
	if err != nil {
		t.Fatalf("创建 Alpha 投稿: %v", err)
	}
	gotID, createdBlog, err := s.ApproveSubmission(existingSubID, now)
	if err != nil || createdBlog {
		t.Fatalf("已存在域名不应新建: id=%d created=%v err=%v", gotID, createdBlog, err)
	}
	blogsAfter, _ := s.ListBlogs()
	if len(blogsAfter) != len(blogs)+0 { // 只有 myblog 新增过；Alpha 通过后数量不变
		t.Errorf("博客数量不应变化，之前 %d 之后 %d", len(blogs), len(blogsAfter))
	}
	pending, _ := s.ListSubmissions("pending")
	for _, sub := range pending {
		if sub.ID == existingSubID {
			t.Errorf("已通过的投稿不应留在 pending: %+v", sub)
		}
	}

	// 拒绝：必须带原因，且不能重复审核。
	rejID, _, err := s.CreateSubmission(model.Submission{Name: "待拒绝", URL: "https://reject.example"}, now)
	if err != nil {
		t.Fatalf("创建拒绝样本: %v", err)
	}
	if err := s.RejectSubmission(rejID, "  ", now); err == nil {
		t.Errorf("空原因不应允许拒绝")
	}
	if err := s.RejectSubmission(rejID, "站点已无法访问", now); err != nil {
		t.Fatalf("RejectSubmission: %v", err)
	}
	if err := s.RejectSubmission(rejID, "再次拒绝", now); err == nil {
		t.Errorf("重复拒绝应报错")
	}
	all, _ := s.ListSubmissions("all")
	var rejected model.Submission
	for _, sub := range all {
		if sub.ID == rejID {
			rejected = sub
		}
	}
	if rejected.Status != model.SubmissionRejected || rejected.ReviewNote != "站点已无法访问" || rejected.ReviewedAt == "" {
		t.Errorf("拒绝后的投稿记录不符: %+v", rejected)
	}

	// 校验：缺少名称/非 http 地址应报错。
	if _, _, err := s.CreateSubmission(model.Submission{Name: "", URL: "https://x.example"}, now); err == nil {
		t.Errorf("空名称应报错")
	}
	if _, _, err := s.CreateSubmission(model.Submission{Name: "X", URL: "ftp://x.example"}, now); err == nil {
		t.Errorf("非 http 地址应报错")
	}
	if _, _, err := s.CreateSubmission(model.Submission{Name: "X", URL: "https://x.example", FeedURL: "not-a-url"}, now); err == nil {
		t.Errorf("非法 RSS 地址应报错")
	}
}

func TestGetSubmissionByIssue(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "issue.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()
	now := "2026-12-31T12:00:00Z"

	id, created, err := s.CreateSubmission(model.Submission{Name: "Issue 投稿", URL: "https://issue.example", IssueNumber: 42}, now)
	if err != nil || !created {
		t.Fatalf("CreateSubmission: id=%d created=%v err=%v", id, created, err)
	}
	sub, err := s.GetSubmissionByIssue(42)
	if err != nil {
		t.Fatalf("GetSubmissionByIssue: %v", err)
	}
	if sub.ID != id || sub.Name != "Issue 投稿" || sub.IssueNumber != 42 || sub.Status != model.SubmissionPending {
		t.Errorf("按 Issue 查到的投稿不符: %+v", sub)
	}
	if _, err := s.GetSubmissionByIssue(999); err == nil || !strings.Contains(err.Error(), "Issue #999") {
		t.Errorf("不存在的 Issue 应报错并带编号，实际 %v", err)
	}
	if _, err := s.GetSubmissionByIssue(0); err == nil {
		t.Errorf("非法 Issue 编号应报错")
	}
	// 审核后仍可按 Issue 编号定位（用于 reply / 重复审核提示）。
	if _, _, err := s.ApproveSubmission(sub.ID, now); err != nil {
		t.Fatalf("ApproveSubmission: %v", err)
	}
	if after, err := s.GetSubmissionByIssue(42); err != nil || after.ID != id || after.Status != model.SubmissionApproved {
		t.Errorf("审核后按 Issue 查询不符: sub=%+v err=%v", after, err)
	}
}
