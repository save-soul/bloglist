# 同路 SameWay（bloglist）

> 中文独立博客目录 · https://sameway.org

从 [timqian/chinese-independent-blogs](https://github.com/timqian/chinese-independent-blogs) 每日同步名单的中文独立博客目录站。
数据层自持（SQLite 单一事实源），站点是纯静态页面；已具备 RSS 抓取、本地收录、投稿审核与本地覆盖能力。

当前进度：
- **P0 目录站**：上游同步 + 列表/标签/详情页 + 搜索筛选 + OPML 导出。
- **P1 文章与本地收录**：RSS 抓取器（条件请求、分级频率、失败退避）→ 「最新」页与博客详情页文章列表；`add` 命令写入 `source = local`。
- **P2 投稿与运营**：`/submit/` 投稿页 + GitHub Issue 表单；`submit` / `review`（列表、通过、拒绝、从 Issue 拉取）审核流；`override` 本地覆盖管理（名称 / 标签 / RSS / 隐藏）；首页与标签页渐进加载、显示最近更新，标签页展示该标签下的最新文章。
- **P3 订阅与闭环**：站点级 RSS `/feed.xml`（最新文章聚合）与 `sitemap.xml`；首页「编辑精选」（`override -featured`）；`/latest/` 渐进加载；`review approve / reject -reply` 在投稿 Issue 下回复结果并关闭。

## 目录结构

```
cmd/bloglist/           Go CLI：sync、crawl、add、submit、review、override、export、stats
internal/model/         共享数据结构
internal/upstream/      上游 CSV / README 解析、URL 归一化、标签拆分
internal/store/         SQLite 建表与迁移、快照记录、合并规则、抓取状态、投稿审核、覆盖层
internal/feed/          RSS 2.0 / Atom / RDF 解析（含 GBK 等编码与脏字符容错）
internal/crawler/       并发抓取：条件请求、分级频率、失败退避、文章入库
internal/submission/    投稿 Issue 正文解析、GitHub API 拉取/评论/关闭
internal/export/        导出 site/src/data/*.json、site/public/feed.opml 与 feed.xml
.github/ISSUE_TEMPLATE/ GitHub Issue 表单模板（submit-blog.yml 投稿）
data/blogs.db           SQLite 单一事实源（gitignored，注意备份）
data/snapshots/         上游原始文件快照，仅内容变化时写入（gitignored）
site/                   Astro 静态站
  src/consts.ts         站点名（同路 / SameWay）、域名、标语、描述、投稿仓库/邮箱
  src/pages/submit.astro 投稿页（表单生成 Issue / 复制内容）
  src/pages/sitemap.xml.ts 构建时生成 /sitemap.xml（标签与博客页 slug 与路由同源）
  src/data/blogs.json   生成产物（需提交）
  src/data/posts.json   生成产物（需提交）
  src/data/blogPosts.json 生成产物（需提交）
  public/feed.opml      生成产物（需提交）
  public/feed.xml       生成产物（需提交，站点级 RSS）
  public/robots.txt     含 Sitemap 声明
```

## 快速开始

前置：Go 1.24+、Node 22+。

```sh
# 1. 同步上游名单、合并进 SQLite、导出站点数据
go run ./cmd/bloglist sync

# 2. 抓取到期博客的 RSS（写入文章并自动导出）
go run ./cmd/bloglist crawl

# 3. 构建静态站（产物在 site/dist）
cd site && npm install && npm run build

# 4. 本地预览
npx astro preview        # http://localhost:4321
```

## 常用命令

| 命令 | 作用 |
| --- | --- |
| `go run ./cmd/bloglist sync` | 拉取上游 CSV + README → 写入 SQLite → 导出站点数据（每日一次） |
| `go run ./cmd/bloglist crawl` | 抓取到期博客的 RSS/Atom → 写入 posts、更新抓取状态 → 自动导出 |
| `go run ./cmd/bloglist crawl -limit 20 -only ruanyifeng.com` | 只抓前 N 个 / 指定域名的到期博客（调试用） |
| `go run ./cmd/bloglist crawl -dead` | 连上游标记为疑似失效的博客一起抓（默认只抓活跃与本地收录） |
| `go run ./cmd/bloglist add -name "名称" -url "https://..." -feed "https://.../feed" -tags "标签A;标签B"` | 新增一条本地收录（`source = local`），上游已有同域名时不重复添加 |
| `go run ./cmd/bloglist submit -name "名称" -url "https://..." -feed "..." -tags "..." -contact "..." -note "..."` | 手动记录一条待审核投稿（写入 `submissions`，不直接上线） |
| `go run ./cmd/bloglist review list -status pending` | 查看投稿队列（`-status` 可选 `pending` / `approved` / `rejected` / `all`） |
| `go run ./cmd/bloglist review approve 3` | 通过投稿：新域名新建 `source = local` 博客并自动导出；域名已存在则只关联 |
| `go run ./cmd/bloglist review approve 3 -reply -repo owner/name` | 通过后在该投稿的 GitHub Issue 下回复收录说明并关闭（Token 默认读 `GITHUB_TOKEN`） |
| `go run ./cmd/bloglist review reject 3 -note "原因"` | 拒绝投稿，必须填写拒绝原因 |
| `go run ./cmd/bloglist review reject 3 -note "原因" -reply -repo owner/name` | 拒绝后在 Issue 下回复原因并关闭 |
| `go run ./cmd/bloglist review pull -repo owner/name` | 拉取仓库 open issues 中的投稿并写入队列；Token 默认读环境变量 `GITHUB_TOKEN`，也可用 `-token` |
| `go run ./cmd/bloglist override list` | 列出本地覆盖记录 |
| `go run ./cmd/bloglist override set -url-key example.com -name "名称" -tags "a;b" -feed "https://.../feed" -hidden true -featured true` | 设置名称 / 标签 / RSS / 隐藏 / 首页精选的本地覆盖（可只传其中若干项），自动导出 |
| `go run ./cmd/bloglist override clear -url-key example.com -field name` | 清除覆盖，`-field all` 或不传则清除该博客的全部覆盖 |
| `go run ./cmd/bloglist export` | 不联网，按现有数据库重新导出 |
| `go run ./cmd/bloglist stats` | 查看数据库内的数量统计（含待审核投稿数） |
| `go test ./...` | 解析、合并规则、抓取器、投稿审核与覆盖层的测试 |

### 抓取策略

- 只抓有 RSS 地址且状态为活跃或本地收录的博客；默认跳过疑似失效的 440 条。
- 请求带 `If-None-Match` / `If-Modified-Since`，命中 304 视为成功且不重复写文章。
- 抓取频率按最近一篇文章的发布时间分级：30 天内有更新 → 1 小时；一年内 → 4 小时；其余 → 24 小时。
- 失败退避：15 分钟起逐次翻倍（15 分钟 → 30 分钟 → …… → 16 小时，封顶 16 小时）；成功后计数归零。
- `crawl` 本身只处理「已到期」的博客，可以放心地每 10–30 分钟跑一次（crontab / 计划任务）。
- 文章按 guid（缺省用链接）哈希去重，保存在 `posts` 表，不会因文章被挤出 RSS 而丢失。

### 投稿与审核

1. 投稿人在站点的 [`/submit/`](site/src/pages/submit.astro) 填写名称、地址、RSS、标签与联系方式：配置 `SITE_REPO` 后「在 GitHub 上提交」会打开新建 Issue 页面（标题 `[收录] 名称`，正文为 `### 字段` 格式，已预填）；没有 GitHub 账号时可复制投稿内容或通过 `CONTACT_EMAIL` 邮件投稿。
2. 拉取 Issue：`go run ./cmd/bloglist review pull -repo owner/name`（`GITHUB_TOKEN` 可选但建议设置以避免限速）。它会读取仓库的 open issues，按「标题以 `[收录]` / `【收录】` 开头，或带 `submission` 标签」筛选，排除 PR，解析正文写入 `submissions`；同一 Issue 只导入一次，同一域名的待审核投稿不会重复创建。
3. 审核：`review list` 查看队列，`review approve <id>` 通过，`review reject <id> -note "原因"` 拒绝（原因必填）。
   - 通过时若域名不存在 → 新建 `source = local` 的博客并自动导出；
   - 域名已存在（上游或本地已有）→ 只把投稿关联到已有条目，不覆盖字段；如需修正名称/标签/RSS，再用 `override set`。
   - 加 `-reply -repo owner/name`（配合 `GITHUB_TOKEN`）会在关联 Issue 下评论审核结果并关闭：通过写收录说明与站内博客页链接，拒绝写拒绝原因；没有关联 Issue 的投稿只提示跳过。评论失败时不会关闭 Issue，命令返回错误方便重试。
4. `.github/ISSUE_TEMPLATE/submit-blog.yml` 提供了 GitHub 原生的投稿表单，与站点表单字段一致，`review pull` 两种都能解析。

### 本地覆盖（blog_overrides）

- 支持字段：`name`、`tags`、`feed`、`hidden`、`featured`（后两项为 true / false）。覆盖记录保存在独立表里，**不改动上游原始字段**，下一次 `sync` 也不会冲掉。
- `feed` 覆盖同时作用于站点导出、OPML、站点 RSS 与抓取队列；`hidden = 1` 的条目不导出到站点、OPML、站点 RSS，也不会被 `crawl` 抓取。
- `featured = 1` 的条目会在首页顶部的「编辑精选」区块展示（`blogs.json` 中带 `featured: true`）；没有任何精选时该区块不输出。
- `override set` 会先校验所有字段再一次性写入（任一字段非法则整体不生效），写入后自动导出站点数据。

### 每日运行（crontab 示例）

```cron
# 每天 04:20 同步上游名单并重建站点
20 4 * * * cd /path/to/bloglist && go run ./cmd/bloglist sync && (cd site && npm run build)
# 每 20 分钟抓一批到期博客
*/20 * * * * cd /path/to/bloglist && go run ./cmd/bloglist crawl
# 可选：每天 09:00 把新的投稿 Issue 导入待审核队列（审核仍需人工执行 review approve / reject）
0 9 * * * cd /path/to/bloglist && GITHUB_TOKEN=xxx go run ./cmd/bloglist review pull -repo owner/name
```

## 部署

### Cloudflare Pages（或 Vercel / Netlify 等静态托管）

0. 构建前在 `site/src/consts.ts` 配置 `SITE_REPO`（如 `yourname/bloglist`）启用投稿页的 GitHub 按钮；需要邮件投稿再填 `CONTACT_EMAIL`。
1. 把仓库推到 GitHub（仓库同时承载 `.github/ISSUE_TEMPLATE/submit-blog.yml` 投稿表单），在 Pages 新建项目：Root directory 填 `site`，Build command 填 `npm run build`，Output directory 填 `dist`，环境变量 `NODE_VERSION=22`。
2. Pages 的构建只运行 Astro，**不跑 Go 同步与抓取**；`site/src/data/*.json`、`site/public/feed.opml` 与 `site/public/feed.xml` 随仓库提交即可（`sitemap.xml` 在 Astro 构建时生成）。每天在本地或自己的服务器执行 `sync` / `crawl`，提交并推送后 Pages 自动重新构建。
3. 想全自动：在 VPS 的 crontab 里执行 `sync` / `crawl` + `npm run build`，再用 `npx wrangler pages deploy dist` 推送。

### 自己的 VPS

```sh
cd site && npm run build
# 把 site/dist 作为 Nginx / Caddy 的静态目录；定时任务同上
```

抓取器需要能直接访问各博客（VPS 通常可以；本机若走代理，注意 HTTP(S)_PROXY 环境变量会被 Go 自动使用）。

## 数据流与规则

### 上游合并

- 上游 CSV 表头带前导空格、可能含 BOM/CRLF、无 RSS 时写 `None`，解析时均已做容错；`Address` 归一化为域名（小写、去 `www.`）作为 `url_key` 去重键，`id` 首次入库分配后不再变化。
- 活跃/疑似失效状态来自 README 的两张表（截至 2026-12-31 快照：活跃 1259 条、疑似失效 440 条，附失败原因）。CSV 中不在任一列表的记为「状态未知」，上游消失的记为「上游已移除」且不物理删除。
- 标签按分号拆分并做大小写不敏感去重（1699 行原始数据 → 920 个标签）；OPML 只包含活跃且有 RSS 的博客。
- 上游内容不变时不会重复写快照，同步是幂等的。

| 场景 | 行为 |
| --- | --- |
| 上游新增一行 | `url_key` 不存在才插入，`source = upstream`；已存在则只补字段 |
| 本地已收录同域名 | 保留 `source = local` 与本地名称/标签，只更新上游状态 |
| 上游删了一行 | 标 `upstream_state = removed`，不物理删除，页面保留存档 |
| 上游改名 / 改 RSS / 改标签 | 更新上游字段；本地 `blog_overrides` 里的字段优先（用 `override set` 设置名称 / 标签 / RSS / 隐藏） |

### 导出产物

- `blogs.json`：博客目录与抓取状态（`lastOkAt`、`latestPostAt`、`crawlError`）。
- `posts.json`：文章总数、已抓取博客数、最新 300 篇文章（发布时间晚于当前时间 48 小时以上的异常值会回退为抓取时间排序）。
- `blogPosts.json`：每个博客最近 8 篇文章（仅用于构建详情页）。
- `feed.opml`：可导入阅读器的订阅列表（活跃且有 RSS 的博客，含本地收录）。
- `feed.xml`：站点级 RSS 2.0，聚合最新 100 篇文章（标题、原文链接、发布时间、所属博客及站内博客页 `source`）；隐藏博客与无有效链接的条目不会进入。站点所有页面 `<head>` 带 RSS autodiscovery，页脚与 `/latest/` 也有订阅入口。
- `sitemap.xml`：由 Astro 在构建时按 `blogs` 与 `tagGroups` 生成（首页、`/latest/`、`/tags/`、`/submit/`、`/about/` + 全部标签页与博客页，共 2624 条），`robots.txt` 指向它。

## 后续计划（P4）

- 首次部署与自动发布流程（域名 `sameway.org`、Pages 项目与 DNS 已就绪但尚未接入）；投稿配置 `SITE_REPO` / `CONTACT_EMAIL` 待填。
- 审核结果通知（邮件 / Webhook），以及 `review pull` 的增量拉取与标签同步。
- 增长向功能：博客认领、自选标签、精选专题页、按标签的独立 RSS。
- 「最新」时间线只导出最新 300 篇（每次渐进加载 60 篇）；如需更长历史可改成按数据分片导出。

## 许可与署名

名单数据来自上游仓库，遵循 MIT 许可并保留署名；本站与上游无隶属关系。站点页脚与 `/about/` 已包含来源说明。
