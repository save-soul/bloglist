# 独立博客导航（bloglist）

从 [timqian/chinese-independent-blogs](https://github.com/timqian/chinese-independent-blogs) 每日同步名单的中文独立博客目录站。
数据层自持（SQLite 单一事实源），站点是纯静态页面；已具备 RSS 抓取与本地收录能力。

当前进度：
- **P0 目录站**：上游同步 + 列表/标签/详情页 + 搜索筛选 + OPML 导出。
- **P1 文章与本地收录**：RSS 抓取器（条件请求、分级频率、失败退避）→ 「最新」页与博客详情页文章列表；`add` 命令写入 `source = local`。

## 目录结构

```
cmd/bloglist/           Go CLI：sync、crawl、add、export、stats
internal/model/         共享数据结构
internal/upstream/      上游 CSV / README 解析、URL 归一化、标签拆分
internal/store/         SQLite 建表与迁移、快照记录、合并规则、抓取状态与文章
internal/feed/          RSS 2.0 / Atom / RDF 解析（含 GBK 等编码与脏字符容错）
internal/crawler/       并发抓取：条件请求、分级频率、失败退避、文章入库
internal/export/        导出 site/src/data/*.json 与 site/public/feed.opml
data/blogs.db           SQLite 单一事实源（gitignored，注意备份）
data/snapshots/         上游原始文件快照，仅内容变化时写入（gitignored）
site/                   Astro 静态站
  src/consts.ts         站点名、标语、描述（改名改这里）
  src/data/blogs.json   生成产物（需提交）
  src/data/posts.json   生成产物（需提交）
  src/data/blogPosts.json 生成产物（需提交）
  public/feed.opml      生成产物（需提交）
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
| `go run ./cmd/bloglist export` | 不联网，按现有数据库重新导出 |
| `go run ./cmd/bloglist stats` | 查看数据库内的数量统计 |
| `go test ./...` | 解析、合并规则、抓取器（含条件请求与退避）的测试 |

### 抓取策略

- 只抓有 RSS 地址且状态为活跃或本地收录的博客；默认跳过疑似失效的 440 条。
- 请求带 `If-None-Match` / `If-Modified-Since`，命中 304 视为成功且不重复写文章。
- 抓取频率按最近一篇文章的发布时间分级：30 天内有更新 → 1 小时；一年内 → 4 小时；其余 → 24 小时。
- 失败退避：15 分钟起逐次翻倍（15 分钟 → 30 分钟 → …… → 16 小时，封顶 16 小时）；成功后计数归零。
- `crawl` 本身只处理「已到期」的博客，可以放心地每 10–30 分钟跑一次（crontab / 计划任务）。
- 文章按 guid（缺省用链接）哈希去重，保存在 `posts` 表，不会因文章被挤出 RSS 而丢失。

### 每日运行（crontab 示例）

```cron
# 每天 04:20 同步上游名单并重建站点
20 4 * * * cd /path/to/bloglist && go run ./cmd/bloglist sync && (cd site && npm run build)
# 每 20 分钟抓一批到期博客
*/20 * * * * cd /path/to/bloglist && go run ./cmd/bloglist crawl
```

## 部署

### Cloudflare Pages（或 Vercel / Netlify 等静态托管）

1. 把仓库推到 GitHub，在 Pages 新建项目：Root directory 填 `site`，Build command 填 `npm run build`，Output directory 填 `dist`，环境变量 `NODE_VERSION=22`。
2. Pages 的构建只运行 Astro，**不跑 Go 同步与抓取**；`site/src/data/*.json` 与 `site/public/feed.opml` 随仓库提交即可。每天在本地或自己的服务器执行 `sync` / `crawl`，提交并推送后 Pages 自动重新构建。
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
| 上游改名 / 改 RSS / 改标签 | 更新上游字段；本地 `blog_overrides` 里的字段优先（`add` 已可用，编辑界面属 P2） |

### 导出产物

- `blogs.json`：博客目录与抓取状态（`lastOkAt`、`latestPostAt`、`crawlError`）。
- `posts.json`：文章总数、已抓取博客数、最新 300 篇文章（发布时间晚于当前时间 48 小时以上的异常值会回退为抓取时间排序）。
- `blogPosts.json`：每个博客最近 8 篇文章（仅用于构建详情页）。
- `feed.opml`：可导入阅读器的订阅列表。

## 后续计划（P2）

- 投稿入口：静态站配合 GitHub Issue 表单或轻量审核队列，写入 `submissions`，通过后转为 `source = local`。
- 博客覆盖管理界面：改名称、标签、隐藏（表与导出逻辑已就绪）。
- 站点打磨：分页或按需加载、列表显示最近更新时间、站点名与域名落地。

## 许可与署名

名单数据来自上游仓库，遵循 MIT 许可并保留署名；本站与上游无隶属关系。站点页脚与 `/about/` 已包含来源说明。
