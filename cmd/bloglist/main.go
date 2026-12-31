// bloglist 是博客列表站点的数据工具：从上游拉取名单、合并进 SQLite、导出站点数据。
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
	"strings"
	"time"

	"bloglist/internal/crawler"
	"bloglist/internal/export"
	"bloglist/internal/store"
	"bloglist/internal/upstream"
)

func main() {
	cmd := "sync"
	args := os.Args[1:]
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	dbPath := fs.String("db", "data/blogs.db", "SQLite 数据库路径")
	siteDir := fs.String("site", "site", "Astro 站点目录")
	csvURL := fs.String("csv", upstream.CSVURL, "上游 blogs-original.csv 地址")
	readmeURL := fs.String("readme", upstream.ReadmeURL, "上游 README.md 地址")
	crawlLimit := fs.Int("limit", 0, "crawl：本次最多抓取多少个到期博客（0 表示不限）")
	concurrency := fs.Int("concurrency", 16, "crawl：并发抓取数")
	timeout := fs.Duration("timeout", 12*time.Second, "crawl：单个请求超时")
	includeDead := fs.Bool("dead", false, "crawl：同时抓取上游标记为疑似失效的博客")
	only := fs.String("only", "", "crawl：只抓取指定 url_key（域名）")
	addName := fs.String("name", "", "add：博客名称")
	addURL := fs.String("url", "", "add：博客地址")
	addFeed := fs.String("feed", "", "add：RSS 地址")
	addTags := fs.String("tags", "", "add：标签，分号分隔")
	_ = fs.Parse(args)

	var err error
	switch cmd {
	case "sync":
		err = runSync(*dbPath, *siteDir, *csvURL, *readmeURL)
	case "export":
		err = runExport(*dbPath, *siteDir)
	case "stats":
		err = runStats(*dbPath)
	case "crawl":
		err = runCrawl(*dbPath, *siteDir, crawler.Options{
			Concurrency: *concurrency, Timeout: *timeout, Limit: *crawlLimit, IncludeDead: *includeDead, Only: *only, ProgressEvery: 100,
		})
	case "add":
		err = runAdd(*dbPath, *siteDir, *addName, *addURL, *addFeed, *addTags)
	default:
		err = fmt.Errorf("未知子命令 %q（可用：sync / crawl / add / export / stats）", cmd)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "错误:", err)
		os.Exit(1)
	}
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
	fmt.Printf("导出完成: %d 个博客（活跃 %d / 疑似失效 %d / 其他 %d），%d 个标签，OPML %d 条 → %s\n",
		exp.Blogs, exp.Active, exp.Dead, exp.Other, exp.Tags, exp.OPML, filepath.ToSlash(siteDir))
	fmt.Printf("文章数据: 共 %d 篇（已成功抓取 %d 个博客），最新列表 %d 条\n", exp.Posts, exp.CrawledBlogs, exp.Latest)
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
	fmt.Printf("导出完成: %d 个博客，文章 %d 篇（已抓取 %d 个博客），最新列表 %d 条\n", exp.Blogs, exp.Posts, exp.CrawledBlogs, exp.Latest)
	return nil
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
	fmt.Printf("导出完成: %d 个博客（活跃 %d），文章 %d 篇\n", exp.Blogs, exp.Active, exp.Posts)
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
	fmt.Printf("导出完成: %d 个博客（活跃 %d / 疑似失效 %d / 其他 %d），%d 个标签，OPML %d 条\n",
		exp.Blogs, exp.Active, exp.Dead, exp.Other, exp.Tags, exp.OPML)
	fmt.Printf("文章数据: 共 %d 篇（已成功抓取 %d 个博客），最新列表 %d 条\n", exp.Posts, exp.CrawledBlogs, exp.Latest)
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
	fmt.Printf("文章 %d · 投稿 %d\n", sum.Posts, sum.Submissions)
	return nil
}

func sha(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
