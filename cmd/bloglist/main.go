// bloglist 是博客列表站点的数据工具：从上游拉取名单、合并进 SQLite、抓取文章、管理投稿与覆盖、导出站点数据。
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"bloglist/internal/crawler"
	"bloglist/internal/export"
	"bloglist/internal/model"
	"bloglist/internal/store"
	"bloglist/internal/submission"
	"bloglist/internal/upstream"
)

const (
	defaultDB   = "data/blogs.db"
	defaultSite = "site"
)

func main() {
	if err := dispatch(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "错误:", err)
		os.Exit(1)
	}
}

func dispatch(args []string) error {
	cmd := "sync"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "sync":
		fs := flag.NewFlagSet("sync", flag.ContinueOnError)
		db := fs.String("db", defaultDB, "SQLite 数据库路径")
		site := fs.String("site", defaultSite, "Astro 站点目录")
		csvURL := fs.String("csv", upstream.CSVURL, "上游 blogs-original.csv 地址")
		readmeURL := fs.String("readme", upstream.ReadmeURL, "上游 README.md 地址")
		if err := fs.Parse(args); err != nil {
			return err
		}
		return runSync(*db, *site, *csvURL, *readmeURL)
	case "export":
		db, site, err := parseCommon("export", args)
		if err != nil {
			return err
		}
		return runExport(*db, *site)
	case "stats":
		db, err := parseDBOnly("stats", args)
		if err != nil {
			return err
		}
		return runStats(*db)
	case "crawl":
		fs := flag.NewFlagSet("crawl", flag.ContinueOnError)
		db := fs.String("db", defaultDB, "SQLite 数据库路径")
		site := fs.String("site", defaultSite, "Astro 站点目录")
		limit := fs.Int("limit", 0, "本次最多抓取多少个到期博客（0 表示不限）")
		concurrency := fs.Int("concurrency", 16, "并发抓取数")
		timeout := fs.Duration("timeout", 12*time.Second, "单个请求超时")
		includeDead := fs.Bool("dead", false, "同时抓取上游标记为疑似失效的博客")
		only := fs.String("only", "", "只抓取指定 url_key（域名）")
		if err := fs.Parse(args); err != nil {
			return err
		}
		return runCrawl(*db, *site, crawler.Options{
			Concurrency: *concurrency, Timeout: *timeout, Limit: *limit, IncludeDead: *includeDead, Only: *only, ProgressEvery: 100,
		})
	case "add":
		fs := flag.NewFlagSet("add", flag.ContinueOnError)
		db := fs.String("db", defaultDB, "SQLite 数据库路径")
		site := fs.String("site", defaultSite, "Astro 站点目录")
		name := fs.String("name", "", "博客名称")
		rawURL := fs.String("url", "", "博客地址")
		feed := fs.String("feed", "", "RSS 地址")
		tags := fs.String("tags", "", "标签，分号分隔")
		if err := fs.Parse(args); err != nil {
			return err
		}
		return runAdd(*db, *site, *name, *rawURL, *feed, *tags)
	case "submit":
		fs := flag.NewFlagSet("submit", flag.ContinueOnError)
		db := fs.String("db", defaultDB, "SQLite 数据库路径")
		name := fs.String("name", "", "博客名称")
		rawURL := fs.String("url", "", "博客地址")
		feed := fs.String("feed", "", "RSS 地址")
		tags := fs.String("tags", "", "标签，分号分隔")
		contact := fs.String("contact", "", "投稿人联系方式（可选）")
		note := fs.String("note", "", "备注（可选）")
		if err := fs.Parse(args); err != nil {
			return err
		}
		return runSubmit(*db, *name, *rawURL, *feed, *tags, *contact, *note)
	case "review":
		return dispatchReview(args)
	case "override":
		return dispatchOverride(args)
	default:
		return fmt.Errorf("未知子命令 %q（可用：sync / crawl / add / submit / review / override / export / stats）", cmd)
	}
}

func parseCommon(name string, args []string) (db, site *string, err error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	db = fs.String("db", defaultDB, "SQLite 数据库路径")
	site = fs.String("site", defaultSite, "Astro 站点目录")
	if err := fs.Parse(args); err != nil {
		return nil, nil, err
	}
	return db, site, nil
}

func parseDBOnly(name string, args []string) (db *string, err error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	db = fs.String("db", defaultDB, "SQLite 数据库路径")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	return db, nil
}

// splitAction 取出子命令后的第一个动作词；若省略动作（直接跟 flag）则用默认动作。
func splitAction(args []string, def string, known ...string) (action string, rest []string) {
	if len(args) == 0 {
		return def, nil
	}
	for _, k := range known {
		if args[0] == k {
			return k, args[1:]
		}
	}
	if strings.HasPrefix(args[0], "-") {
		return def, args
	}
	return "", args
}

// parseSubmissionID 解析位置参数里的投稿编号；不传返回 0（此时需配合 -issue 使用）。
func parseSubmissionID(args []string) (int64, error) {
	if len(args) == 0 {
		return 0, nil
	}
	if len(args) > 1 {
		return 0, fmt.Errorf("请只提供一个投稿编号（例如：review approve 3）")
	}
	s := strings.TrimPrefix(strings.TrimSpace(args[0]), "#")
	id, err := strconv.ParseInt(s, 10, 64)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("无效的投稿编号: %q", args[0])
	}
	return id, nil
}

// resolveSubmission 兼容按本地投稿编号或 GitHub Issue 编号定位投稿（二者只传一个）。
func resolveSubmission(s *store.Store, id, issue int64) (int64, error) {
	if issue <= 0 {
		return id, nil
	}
	sub, err := s.GetSubmissionByIssue(issue)
	if err != nil {
		return 0, err
	}
	fmt.Printf("Issue #%d 对应投稿 #%d\n", issue, sub.ID)
	return sub.ID, nil
}

func fmtTime(iso string) string {
	t, err := time.Parse(time.RFC3339, iso)
	if err != nil {
		return iso
	}
	return t.UTC().Format("2006-01-02 15:04 UTC")
}

func runSync(dbPath, siteDir, csvURL, readmeURL string) error {
	s, err := store.Open(dbPath)
	if err != nil {
		return err
	}
	defer s.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	client := &http.Client{Timeout: 45 * time.Second}

	fmt.Println("拉取上游 CSV 与 README…")
	csvData, err := upstream.Fetch(ctx, client, csvURL)
	if err != nil {
		return err
	}
	readmeData, err := upstream.Fetch(ctx, client, readmeURL)
	if err != nil {
		return err
	}
	csvSHA := sha(csvData)
	readmeSHA := sha(readmeData)

	rows, dups, err := upstream.ParseCSV(csvData)
	if err != nil {
		return err
	}
	statuses := upstream.ParseReadme(readmeData)

	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339)

	// 内容有变化时才落一份快照文件，便于回溯与审计。
	lastCSV, lastReadme, ok := s.LastSnapshot()
	if !ok || lastCSV != csvSHA || lastReadme != readmeSHA {
		dir := filepath.Join(filepath.Dir(dbPath), "snapshots")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		stamp := now.Format("20060102T150405Z")
		csvPath := filepath.Join(dir, "blogs-original-"+stamp+".csv")
		readmePath := filepath.Join(dir, "README-"+stamp+".md")
		if err := os.WriteFile(csvPath, csvData, 0o644); err != nil {
			return err
		}
		if err := os.WriteFile(readmePath, readmeData, 0o644); err != nil {
			return err
		}
		if err := s.RecordSnapshot(nowStr, csvSHA, readmeSHA, filepath.ToSlash(csvPath), filepath.ToSlash(readmePath), len(rows)); err != nil {
			return err
		}
		fmt.Printf("快照已保存: %s（CSV sha %s…）\n", filepath.ToSlash(csvPath), csvSHA[:12])
	} else {
		fmt.Println("上游内容与上次快照一致，跳过快照写入")
	}

	rep, err := s.Apply(rows, statuses, nowStr)
	if err != nil {
		return err
	}
	fmt.Printf("CSV 解析: %d 行（跳过重复 %d）；README 状态表: %d 条\n", len(rows), dups, len(statuses))
	fmt.Printf("合并结果: 新增 %d · 更新 %d · 未变 %d · 标记移除 %d\n", rep.New, rep.Updated, rep.Unchanged, rep.Removed)
	fmt.Printf("上游分布: 活跃 %d · 疑似失效 %d · 未列出 %d\n", rep.Active, rep.Dead, rep.Unlisted)

	exp, err := export.Export(s, siteDir, nowStr)
	if err != nil {
		return err
	}
	fmt.Printf("导出目录: %s\n", filepath.ToSlash(siteDir))
	printExport(exp)
	return nil
}

func runCrawl(dbPath, siteDir string, opts crawler.Options) error {
	s, err := store.Open(dbPath)
	if err != nil {
		return err
	}
	defer s.Close()
	fmt.Printf("开始抓取到期博客（并发 %d，超时 %s）…\n", opts.Concurrency, opts.Timeout)
	rep, err := crawler.Run(context.Background(), s, opts)
	if err != nil {
		return err
	}
	fmt.Printf("抓取完成: 到期 %d · 成功 %d（其中 304 未修改 %d）· 失败 %d · 新文章 %d · 耗时 %s\n",
		rep.Due, rep.OK, rep.NotModified, rep.Failed, rep.NewPosts, rep.Duration.Round(time.Second))
	if len(rep.Failures) > 0 {
		fmt.Println("失败示例:")
		for _, f := range rep.Failures {
			fmt.Println("  -", f)
		}
	}
	exp, err := export.Export(s, siteDir, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return err
	}
	printExport(exp)
	return nil
}

// printExport 输出一次导出的统一摘要。
func printExport(exp export.Report) {
	fmt.Printf("导出完成: %d 个博客（活跃 %d / 疑似失效 %d / 其他 %d），%d 个标签，OPML %d 条，精选 %d 个\n",
		exp.Blogs, exp.Active, exp.Dead, exp.Other, exp.Tags, exp.OPML, exp.Featured)
	fmt.Printf("文章数据: 共 %d 篇（已成功抓取 %d 个博客），时间线 %d 条 / %d 个分片，站点 RSS %d 条\n", exp.Posts, exp.CrawledBlogs, exp.Timeline, exp.PostShards, exp.FeedItems)
}

func runAdd(dbPath, siteDir, name, rawURL, feedURL, tags string) error {
	s, err := store.Open(dbPath)
	if err != nil {
		return err
	}
	defer s.Close()
	now := time.Now().UTC().Format(time.RFC3339)
	id, created, err := s.AddLocal(name, rawURL, feedURL, tags, now)
	if err != nil {
		return err
	}
	if created {
		fmt.Printf("已添加本地收录 #%d：%s（%s）\n", id, name, rawURL)
	} else {
		fmt.Printf("已存在相同域名的条目 #%d，未做修改：%s\n", id, rawURL)
	}
	exp, err := export.Export(s, siteDir, now)
	if err != nil {
		return err
	}
	printExport(exp)
	return nil
}

func runSubmit(dbPath, name, rawURL, feedURL, tags, contact, note string) error {
	s, err := store.Open(dbPath)
	if err != nil {
		return err
	}
	defer s.Close()
	now := time.Now().UTC().Format(time.RFC3339)
	id, created, err := s.CreateSubmission(model.Submission{
		Name: name, URL: rawURL, FeedURL: feedURL, Tags: tags, Contact: contact, Note: note,
	}, now)
	if err != nil {
		return err
	}
	if created {
		fmt.Printf("已记录投稿 #%d（待审核）：%s（%s）\n", id, strings.TrimSpace(name), strings.TrimSpace(rawURL))
		fmt.Printf("查看队列：bloglist review list；通过：bloglist review approve %d\n", id)
	} else {
		fmt.Printf("已存在待审核的同域名投稿 #%d，未重复记录\n", id)
	}
	return nil
}

func dispatchReview(args []string) error {
	action, rest := splitAction(args, "list", "list", "approve", "reject", "pull")
	if action == "" {
		return fmt.Errorf("未知 review 动作 %q（可用：list / approve / reject / pull）", args[0])
	}
	fs := flag.NewFlagSet("review "+action, flag.ContinueOnError)
	db := fs.String("db", defaultDB, "SQLite 数据库路径")
	site := fs.String("site", defaultSite, "Astro 站点目录（approve 通过后自动导出）")
	status := fs.String("status", "pending", "list：筛选状态 pending / approved / rejected / all")
	note := fs.String("note", "", "reject：拒绝原因（必填）")
	repo := fs.String("repo", "", "pull / reply：GitHub 仓库 owner/name")
	token := fs.String("token", "", "pull / reply：GitHub Token（默认读取环境变量 GITHUB_TOKEN）")
	label := fs.String("label", "submission", "pull：投稿标签")
	limit := fs.Int("limit", 100, "pull：最多处理的投稿 Issue 数")
	apiBase := fs.String("api", "https://api.github.com", "GitHub API 地址（调试用）")
	issue := fs.Int64("issue", 0, "approve / reject：按 GitHub Issue 编号定位投稿（需先 review pull 导入）")
	reply := fs.Bool("reply", false, "approve / reject：在关联的 Issue 下回复结果并关闭（需要 -repo 与 Token）")
	if err := fs.Parse(rest); err != nil {
		return err
	}
	tok := *token
	if tok == "" {
		tok = os.Getenv("GITHUB_TOKEN")
	}
	replyOpts := submission.ReplyOptions{APIBase: *apiBase, Repo: *repo, Token: tok}
	switch action {
	case "list":
		return runReviewList(*db, *status)
	case "approve":
		id, err := parseSubmissionID(fs.Args())
		if err != nil {
			return err
		}
		if id > 0 && *issue > 0 {
			return fmt.Errorf("投稿编号与 -issue 只能二选一")
		}
		if id == 0 && *issue <= 0 {
			return fmt.Errorf("请提供投稿编号（例如：review approve 3）或 -issue <GitHub Issue 编号>")
		}
		return runReviewApprove(*db, *site, id, *issue, *reply, replyOpts)
	case "reject":
		id, err := parseSubmissionID(fs.Args())
		if err != nil {
			return err
		}
		if id > 0 && *issue > 0 {
			return fmt.Errorf("投稿编号与 -issue 只能二选一")
		}
		if id == 0 && *issue <= 0 {
			return fmt.Errorf("请提供投稿编号（例如：review reject 3 -note \"原因\"）或 -issue <GitHub Issue 编号>")
		}
		return runReviewReject(*db, id, *issue, *note, *reply, replyOpts)
	case "pull":
		return runReviewPull(*db, *repo, tok, *label, *apiBase, *limit)
	}
	return nil
}

var submissionStatusLabel = map[string]string{
	model.SubmissionPending:  "待审核",
	model.SubmissionApproved: "已通过",
	model.SubmissionRejected: "已拒绝",
}

func runReviewList(dbPath, status string) error {
	status = strings.ToLower(strings.TrimSpace(status))
	if status == "" {
		status = "all"
	}
	switch status {
	case "pending", "approved", "rejected", "all":
	default:
		return fmt.Errorf("未知状态 %q（可用：pending / approved / rejected / all）", status)
	}
	s, err := store.Open(dbPath)
	if err != nil {
		return err
	}
	defer s.Close()
	subs, err := s.ListSubmissions(status)
	if err != nil {
		return err
	}
	if len(subs) == 0 {
		if status == "pending" {
			fmt.Println("没有待审核的投稿。")
		} else {
			fmt.Println("没有符合条件的投稿。")
		}
		return nil
	}
	for _, sub := range subs {
		label := submissionStatusLabel[sub.Status]
		if label == "" {
			label = sub.Status
		}
		fmt.Printf("#%d  [%s]  提交于 %s", sub.ID, label, fmtTime(sub.CreatedAt))
		if sub.IssueNumber > 0 {
			fmt.Printf("  GitHub Issue #%d", sub.IssueNumber)
		}
		fmt.Println()
		fmt.Printf("    名称: %s\n", sub.Name)
		fmt.Printf("    地址: %s\n", sub.URL)
		if sub.FeedURL != "" {
			fmt.Printf("    RSS : %s\n", sub.FeedURL)
		}
		if sub.Tags != "" {
			fmt.Printf("    标签: %s\n", sub.Tags)
		}
		if sub.Contact != "" {
			fmt.Printf("    联系: %s\n", sub.Contact)
		}
		if sub.Note != "" {
			fmt.Printf("    备注: %s\n", sub.Note)
		}
		if sub.Status != model.SubmissionPending {
			fmt.Printf("    审核: %s", fmtTime(sub.ReviewedAt))
			switch sub.Status {
			case model.SubmissionApproved:
				fmt.Printf(" → 博客 #%d", sub.BlogID)
				if sub.ReviewNote != "" {
					fmt.Printf("（%s）", sub.ReviewNote)
				}
			case model.SubmissionRejected:
				if sub.ReviewNote != "" {
					fmt.Printf("  原因: %s", sub.ReviewNote)
				}
			}
			fmt.Println()
		}
		fmt.Println()
	}
	return nil
}

func runReviewApprove(dbPath, siteDir string, id, issue int64, reply bool, ro submission.ReplyOptions) error {
	s, err := store.Open(dbPath)
	if err != nil {
		return err
	}
	defer s.Close()
	id, err = resolveSubmission(s, id, issue)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	blogID, created, err := s.ApproveSubmission(id, now)
	if err != nil {
		return err
	}
	if created {
		fmt.Printf("已通过投稿 #%d → 新建本地收录博客 #%d\n", id, blogID)
		exp, err := export.Export(s, siteDir, now)
		if err != nil {
			return err
		}
		printExport(exp)
	} else {
		fmt.Printf("已通过投稿 #%d → 域名已存在（博客 #%d），未新建条目\n", id, blogID)
		fmt.Println("如需调整名称/标签/RSS，可运行：bloglist override set -url-key <域名> -name \"...\" -tags \"...\"")
	}
	if reply {
		sub, gerr := s.GetSubmission(id)
		if gerr != nil {
			return gerr
		}
		return replyToIssue(sub, approveReply(sub, blogID, created), ro)
	}
	return nil
}

func runReviewReject(dbPath string, id, issue int64, note string, reply bool, ro submission.ReplyOptions) error {
	s, err := store.Open(dbPath)
	if err != nil {
		return err
	}
	defer s.Close()
	id, err = resolveSubmission(s, id, issue)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if err := s.RejectSubmission(id, note, now); err != nil {
		return err
	}
	fmt.Printf("已拒绝投稿 #%d：%s\n", id, strings.TrimSpace(note))
	if reply {
		sub, gerr := s.GetSubmission(id)
		if gerr != nil {
			return gerr
		}
		return replyToIssue(sub, rejectReply(sub, sub.ReviewNote), ro)
	}
	return nil
}

// replyToIssue 在投稿关联的 GitHub Issue 下回复审核结果并关闭；没有关联 Issue 时只提示不报错。
func replyToIssue(sub model.Submission, body string, ro submission.ReplyOptions) error {
	if sub.IssueNumber <= 0 {
		fmt.Printf("投稿 #%d 没有关联的 GitHub Issue，跳过回复\n", sub.ID)
		return nil
	}
	if strings.TrimSpace(ro.Repo) == "" {
		return fmt.Errorf("回复 Issue 需要用 -repo owner/name 指定仓库")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client := &http.Client{Timeout: 20 * time.Second}
	if err := submission.ReplyAndCloseIssue(ctx, client, ro, int(sub.IssueNumber), body); err != nil {
		return fmt.Errorf("投稿已审核，但回复 Issue #%d 失败: %w（可补充 Token 后重试，或手动回复并关闭）", sub.IssueNumber, err)
	}
	fmt.Printf("已在 Issue #%d 回复审核结果并关闭\n", sub.IssueNumber)
	return nil
}

// approveReply 生成通过投稿时的 Issue 回复文案。
func approveReply(sub model.Submission, blogID int64, created bool) string {
	name := strings.TrimSpace(sub.Name)
	page := strings.TrimRight(export.SiteURL, "/") + "/b/" + export.Slug(sub.URLKey) + "/"
	var b strings.Builder
	fmt.Fprintf(&b, "感谢投稿！「%s」已收录到 %s 目录 🎉\n\n", name, export.SiteName)
	if created {
		fmt.Fprintf(&b, "- 博客名称：%s\n- 博客地址：%s\n- 博客页面：%s\n", name, strings.TrimSpace(sub.URL), page)
	} else {
		fmt.Fprintf(&b, "- 博客地址：%s 之前已在目录中，本次只做了关联，未重复收录\n- 博客页面：%s\n", strings.TrimSpace(sub.URL), page)
	}
	b.WriteString("\n如果名称、标签或 RSS 需要更正，直接回复这条 Issue 即可。\n—— 自动消息")
	return b.String()
}

// rejectReply 生成拒绝投稿时的 Issue 回复文案。
func rejectReply(sub model.Submission, note string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "感谢投稿。经审核，暂时没有收录「%s」（%s）。\n\n", strings.TrimSpace(sub.Name), strings.TrimSpace(sub.URL))
	fmt.Fprintf(&b, "原因：%s\n\n", strings.TrimSpace(note))
	b.WriteString("修正后欢迎重新提交，谢谢理解。\n—— 自动消息")
	return b.String()
}

func runReviewPull(dbPath, repo, token, label, apiBase string, limit int) error {
	s, err := store.Open(dbPath)
	if err != nil {
		return err
	}
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	client := &http.Client{Timeout: 30 * time.Second}
	fmt.Printf("拉取 %s 的 open issues 中的投稿…\n", repo)
	issues, err := submission.FetchSubmissionIssues(ctx, client, submission.FetchOptions{
		APIBase: apiBase, Repo: repo, Token: token, Label: label, Limit: limit,
	})
	if err != nil {
		return err
	}
	if len(issues) == 0 {
		fmt.Println("没有发现投稿类 Issue（标题以 [收录] 开头或带 submission 标签）。")
		return nil
	}
	now := time.Now().UTC().Format(time.RFC3339)
	imported, existing := 0, 0
	var invalid []string
	for _, issue := range issues {
		f, perr := submission.ParseIssueBody(issue.Body)
		if perr != nil {
			invalid = append(invalid, fmt.Sprintf("#%d: %v", issue.Number, perr))
			continue
		}
		_, created, cerr := s.CreateSubmission(model.Submission{
			Name: f.Name, URL: f.URL, FeedURL: f.FeedURL, Tags: f.Tags,
			Contact: f.Contact, Note: f.Note, IssueNumber: int64(issue.Number),
		}, now)
		if cerr != nil {
			invalid = append(invalid, fmt.Sprintf("#%d: %v", issue.Number, cerr))
			continue
		}
		if created {
			imported++
			fmt.Printf("  + Issue #%d → %s（%s）\n", issue.Number, f.Name, f.URL)
		} else {
			existing++
		}
	}
	fmt.Printf("导入完成: 新增 %d · 已存在 %d · 无效 %d\n", imported, existing, len(invalid))
	if len(invalid) > 0 {
		fmt.Println("无效或跳过的 Issue:")
		for _, it := range invalid {
			fmt.Println("  -", it)
		}
	}
	if imported > 0 {
		fmt.Println("运行 bloglist review list 查看并审核。")
	}
	return nil
}

func dispatchOverride(args []string) error {
	action, rest := splitAction(args, "list", "list", "set", "clear")
	if action == "" {
		return fmt.Errorf("未知 override 动作 %q（可用：list / set / clear）", args[0])
	}
	fs := flag.NewFlagSet("override "+action, flag.ContinueOnError)
	db := fs.String("db", defaultDB, "SQLite 数据库路径")
	site := fs.String("site", defaultSite, "Astro 站点目录（set / clear 后自动导出）")
	urlKey := fs.String("url-key", "", "博客域名（如 example.com）或地址")
	name := fs.String("name", "", "set：覆盖名称")
	tags := fs.String("tags", "", "set：覆盖标签，分号分隔")
	feed := fs.String("feed", "", "set：覆盖 RSS 地址")
	hidden := fs.String("hidden", "", "set：是否隐藏（true / false）")
	featured := fs.String("featured", "", "set：是否设为首页精选（true / false）")
	field := fs.String("field", "all", "clear：要清除的字段 name / tags / feed / hidden / featured / all")
	if err := fs.Parse(rest); err != nil {
		return err
	}
	switch action {
	case "list":
		return runOverrideList(*db)
	case "set":
		provided := map[string]bool{}
		fs.Visit(func(f *flag.Flag) {
			switch f.Name {
			case "name", "tags", "feed", "hidden", "featured":
				provided[f.Name] = true
			}
		})
		values := map[string]string{}
		if provided["name"] {
			values["name"] = *name
		}
		if provided["tags"] {
			values["tags"] = *tags
		}
		if provided["feed"] {
			values["feed"] = *feed
		}
		if provided["hidden"] {
			values["hidden"] = *hidden
		}
		if provided["featured"] {
			values["featured"] = *featured
		}
		return runOverrideSet(*db, *site, *urlKey, values)
	case "clear":
		return runOverrideClear(*db, *site, *urlKey, *field)
	}
	return nil
}

func runOverrideList(dbPath string) error {
	s, err := store.Open(dbPath)
	if err != nil {
		return err
	}
	defer s.Close()
	ovs, err := s.ListOverrides()
	if err != nil {
		return err
	}
	if len(ovs) == 0 {
		fmt.Println("没有本地覆盖记录。")
		return nil
	}
	var lastID int64
	for _, o := range ovs {
		if o.BlogID != lastID {
			fmt.Printf("#%d  %s  （%s）\n", o.BlogID, o.URLKey, o.BlogName)
			lastID = o.BlogID
		}
		fmt.Printf("    %-6s = %s  （更新于 %s）\n", o.Field, o.Value, fmtTime(o.UpdatedAt))
	}
	return nil
}

func runOverrideSet(dbPath, siteDir, urlKey string, values map[string]string) error {
	if strings.TrimSpace(urlKey) == "" {
		return fmt.Errorf("请用 -url-key 指定博客域名")
	}
	if len(values) == 0 {
		return fmt.Errorf("请至少指定一个要覆盖的字段：-name / -tags / -feed / -hidden / -featured")
	}
	s, err := store.Open(dbPath)
	if err != nil {
		return err
	}
	defer s.Close()
	now := time.Now().UTC().Format(time.RFC3339)
	blogID, normalized, err := s.SetOverrides(urlKey, values, now)
	if err != nil {
		return err
	}
	keys := make([]string, 0, len(normalized))
	for k := range normalized {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%s", k, normalized[k]))
	}
	fmt.Printf("已设置博客 #%d（%s）的覆盖：%s\n", blogID, strings.TrimSpace(urlKey), strings.Join(parts, "，"))
	exp, err := export.Export(s, siteDir, now)
	if err != nil {
		return err
	}
	printExport(exp)
	return nil
}

func runOverrideClear(dbPath, siteDir, urlKey, field string) error {
	if strings.TrimSpace(urlKey) == "" {
		return fmt.Errorf("请用 -url-key 指定博客域名")
	}
	s, err := store.Open(dbPath)
	if err != nil {
		return err
	}
	defer s.Close()
	now := time.Now().UTC().Format(time.RFC3339)
	removed, err := s.ClearOverride(urlKey, field, now)
	if err != nil {
		return err
	}
	if removed == 0 {
		fmt.Printf("%s 没有需要清除的覆盖（字段：%s）\n", strings.TrimSpace(urlKey), field)
		return nil
	}
	fmt.Printf("已清除 %s 的 %d 条覆盖（字段：%s）\n", strings.TrimSpace(urlKey), removed, field)
	exp, err := export.Export(s, siteDir, now)
	if err != nil {
		return err
	}
	printExport(exp)
	return nil
}

func runExport(dbPath, siteDir string) error {
	s, err := store.Open(dbPath)
	if err != nil {
		return err
	}
	defer s.Close()
	exp, err := export.Export(s, siteDir, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return err
	}
	printExport(exp)
	return nil
}

func runStats(dbPath string) error {
	s, err := store.Open(dbPath)
	if err != nil {
		return err
	}
	defer s.Close()
	sum, err := s.Stats()
	if err != nil {
		return err
	}
	fmt.Printf("博客总数 %d（活跃 %d · 疑似失效 %d · 未列出 %d · 已移除 %d · 本地收录 %d）\n",
		sum.Total, sum.Active, sum.Dead, sum.Unlisted, sum.Removed, sum.Local)
	fmt.Printf("文章 %d · 投稿 %d（待审核 %d）\n", sum.Posts, sum.Submissions, sum.PendingSubs)
	return nil
}

func sha(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
