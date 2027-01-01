# 同路 SameWay（bloglist）

> 中文独立博客目录 · https://sameway.org

从 [timqian/chinese-independent-blogs](https://github.com/timqian/chinese-independent-blogs) 每日同步名单的中文独立博客目录站。
数据层自持（SQLite 单一事实源），站点是纯静态页面；已具备 RSS 抓取、本地收录、投稿审核与本地覆盖能力。

当前进度：
- **P0 目录站**：上游同步 + 列表/标签/详情页 + 搜索筛选 + OPML 导出。
- **P1 文章与本地收录**：RSS 抓取器（条件请求、分级频率、失败退避）→ 「最新」页与博客详情页文章列表；`add` 命令写入 `source = local`。
- **P2 投稿与运营**：`/submit/` 投稿页 + GitHub Issue 表单；`submit` / `review`（列表、通过、拒绝、从 Issue 拉取）审核流；`override` 本地覆盖管理（名称 / 标签 / RSS / 隐藏）；首页、标签总览与标签页渐进加载、显示最近更新，标签页展示该标签下的最新文章。
- **P3 订阅与闭环**：站点级 RSS `/feed.xml`（最新文章聚合）与 `sitemap.xml`；首页「编辑精选」（`override -featured`）；`/latest/` 时间线导出全部分片并静态分页（每页 60 篇）；`review approve / reject -reply` 在投稿 Issue 下回复结果并关闭。
- **自动化运营**：GitHub Actions 定时 `sync` / `crawl` / `review pull` 并自动提交数据（SQLite 通过 Actions 缓存持久化，有实质变化才提交）；Actions 页面手动 Run workflow 在线审核投稿（按 Issue 编号通过 / 拒绝并回复关闭）。
- **SEO 与分享**：canonical / Open Graph / Twitter Card 与默认分享图 `/og.png`；JSON-LD（WebSite + SearchAction、BreadcrumbList、ItemList 等）；`/?q=` 搜索直达；自定义 404（`noindex`）；`sitemap.xml` 只提交 5 个核心入口 + 近 365 天有文章的活跃博客页（构建时按规则自动生成，条数随数据变化），薄内容标签页与时间线深分页 `noindex,follow`。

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
.github/workflows/update.yml  GitHub Actions 定时任务：sync / crawl / review pull 并自动提交数据
.github/workflows/review.yml  GitHub Actions 手动审核：按 Issue 编号 approve / reject 并回复关闭
scripts/data-changed.mjs 判断导出数据是否有实质变化（忽略时间戳，供 Actions 决定是否提交）
site/scripts/check-sitemap.mjs 构建后校验 sitemap.xml 是否符合自动生成规则（`npm run build` 自动执行）
data/blogs.db           SQLite 单一事实源（gitignored，注意备份）
data/snapshots/         上游原始文件快照，仅内容变化时写入（gitignored）
site/                   Astro 静态站
  src/consts.ts         站点名（同路 / SameWay）、域名、标语、描述、投稿仓库/邮箱
  src/lib/seo.ts        站点级 SEO 常量与 JSON-LD 构造工具
  src/pages/submit.astro 投稿页（表单生成 Issue / 复制内容）
  src/pages/404.astro   自定义 404 页（noindex）
  src/pages/sitemap.xml.ts 构建时自动生成 /sitemap.xml（只收核心入口 + 近 365 天有文章的活跃博客页，按页输出 lastmod；无需手动维护）
  src/data/blogs.json   生成产物（需提交）
  src/data/posts.json   生成产物（需提交，时间线元信息）
  src/data/posts/       生成产物（需提交，shard-XXXX.json 全量时间线分片）
  src/data/blogPosts.json 生成产物（需提交）
  public/feed.opml      生成产物（需提交）
  public/feed.xml       生成产物（需提交，站点级 RSS）
  public/og.png         1200×630 默认分享图（Open Graph / Twitter Card）
  public/icon-192.png、icon-512.png  触屏图标与 Organization logo
  public/robots.txt     含 Sitemap 声明
```

## 快速开始

前置：Go 1.26+、Node 22+。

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
| `go run ./cmd/bloglist review approve -issue 12 -reply -repo owner/name` | 按 GitHub Issue 编号通过投稿（需先 `review pull` 导入；与本地投稿编号二选一） |
| `go run ./cmd/bloglist review reject 3 -note "原因"` | 拒绝投稿，必须填写拒绝原因 |
| `go run ./cmd/bloglist review reject 3 -note "原因" -reply -repo owner/name` | 拒绝后在 Issue 下回复原因并关闭 |
| `go run ./cmd/bloglist review reject -issue 12 -note "原因" -reply -repo owner/name` | 按 GitHub Issue 编号拒绝投稿并回复关闭 |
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
   - 也可以用 `-issue <GitHub Issue 编号>` 代替本地投稿编号（如 `review approve -issue 12 -reply -repo owner/name`），无需先 `review list` 查编号；两者只能传一个。
4. `.github/ISSUE_TEMPLATE/submit-blog.yml` 提供了 GitHub 原生的投稿表单，与站点表单字段一致，`review pull` 两种都能解析。
5. 在线审核（GitHub Actions）：仓库已配置 `Review submission` workflow，在 Actions 页面点 Run workflow 填 Issue 编号、`approve / reject` 与拒绝原因即可，无需本机环境（详见下方「定时运行（GitHub Actions）」）。

### 本地覆盖（blog_overrides）

- 支持字段：`name`、`tags`、`feed`、`hidden`、`featured`（后两项为 true / false）。覆盖记录保存在独立表里，**不改动上游原始字段**，下一次 `sync` 也不会冲掉。
- `feed` 覆盖同时作用于站点导出、OPML、站点 RSS 与抓取队列；`hidden = 1` 的条目不导出到站点、OPML、站点 RSS，也不会被 `crawl` 抓取。
- `featured = 1` 的条目会在首页顶部的「编辑精选」区块展示（`blogs.json` 中带 `featured: true`）；没有任何精选时该区块不输出。
- `override set` 会先校验所有字段再一次性写入（任一字段非法则整体不生效），写入后自动导出站点数据。

### 定时运行（GitHub Actions）

仓库内已配置两个 workflow，由 GitHub Actions 代替本机定时任务：

- `.github/workflows/update.yml`（定时 + 手动）
  - 每 3 小时整点（UTC，北京时间 08:00 / 11:00 / … / 05:00）执行 `crawl`；每天北京时间 04:00 执行 `sync`；每天北京时间 09:00 执行 `review pull`。
  - 也可以在 Actions 页面手动 Run workflow，选择 `all / crawl / sync / pull`。
  - 抓取节奏定为每 3 小时（约 8 次/天）：`crawl` 每次都会刷新 `generatedAt` / `lastOkAt`，而新文章几乎每小时都有，若每小时提交一次数据，很快就会用满 Cloudflare Pages 免费版每月 500 次的构建额度。需要更快更新可以把 cron 改回 `0 * * * *`。
- `.github/workflows/review.yml`（手动审核）
  - 在 Actions 页面 Run workflow，填 `issue`（Issue 编号）、`action`（`approve` / `reject`）与 `note`（拒绝原因，`reject` 时必填）；workflow 自动执行：`review pull` 导入 → 按 Issue 编号审核 → 在 Issue 下回复并关闭 → 导出并推送数据。
  - 使用 Actions 内置 `github.token`（workflow 已声明 `contents: write` 与 `issues: write`），不需要另配 PAT。
- **数据库持久化**：`data/blogs.db` 不入库，两个 workflow 用 `actions/cache/restore` + `actions/cache/save` 以 `blogs-db-` 前缀缓存并在每次运行后保存（两者共用 `concurrency: data-main`，串行执行避免互相覆盖）。首次运行没有缓存时，由 `sync` + 全量 `crawl` 自动重建，无需手工种子。
  - 缓存 7 天未被访问会被 GitHub 清理；定时任务每天都在跑，一般不会丢。若担心，可定期另存数据库备份（**不要提交到公开仓库**，数据库内含投稿人联系方式）。
- **只在有实质变化时提交**：`scripts/data-changed.mjs` 会忽略 `generatedAt`、`lastOkAt`、`lastBuildDate` 等每次导出都会刷新、但页面内容不变的字段，只有博客 / 文章 / 标签等实质变化才 `commit` 并 `push`（推送后 Pages 自动重建）；没有实质变化时不会产生空提交，也不会触发无谓的站点构建。
  - 副作用：博客详情页的「最近成功」时间只在同次导出有其它实质变化时才会刷新。
- 仓库里建议手动创建一个 `submission` 标签（`https://github.com/save-soul/bloglist/labels/new`），Issue 表单会自动带上；不创建也不影响识别，标题以 `[收录]` 开头的 Issue 同样会被 `review pull` 导入。

### 本机 / VPS 定时（crontab 示例，可选）

如果不用 GitHub Actions，也可以在本机或 VPS 上定时执行：

```cron
# 每天 04:00 同步上游名单并重建站点
0 4 * * * cd /path/to/bloglist && go run ./cmd/bloglist sync && (cd site && npm run build)
# 每小时整点抓取到期博客
0 * * * * cd /path/to/bloglist && go run ./cmd/bloglist crawl
# 可选：每天 09:00 把新的投稿 Issue 导入待审核队列（审核仍需人工执行 review approve / reject）
0 9 * * * cd /path/to/bloglist && GITHUB_TOKEN=xxx go run ./cmd/bloglist review pull -repo owner/name
```

## 部署

### Cloudflare Pages（或 Vercel / Netlify 等静态托管）

0. 投稿配置在 `site/src/consts.ts`：当前已配置 `SITE_REPO = 'save-soul/bloglist'`（启用投稿页的 GitHub 按钮）与 `CONTACT_EMAIL = 'withzeal@outlook.com'`（启用邮件投稿）。
1. 把仓库推到 GitHub（仓库同时承载 `.github/ISSUE_TEMPLATE/submit-blog.yml` 投稿表单），在 Pages 新建项目：Root directory 填 `site`，Build command 填 `npm run build`，Output directory 填 `dist`，环境变量 `NODE_VERSION=22`。
2. Pages 的构建只运行 `npm run build`（Astro 构建 + sitemap 规则校验），**不跑 Go 同步与抓取**；`site/src/data/*.json`、`site/public/feed.opml` 与 `site/public/feed.xml` 随仓库提交即可（`sitemap.xml` 在每次构建时按规则自动生成，无需手动维护）。数据更新由 GitHub Actions（见「定时运行（GitHub Actions）」）自动执行并提交推送，推送后 Pages 自动重新构建；也可以手动在本地执行 `sync` / `crawl` 后提交。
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

### 列表分页

站内列表分两种：

- **目录类长列表**采用「全量渲染 DOM + 客户端渐进加载」：首屏只显示前 60 条（步长来自 `site/src/consts.ts` 的 `PAGE_SIZE`），点击「显示更多」每次追加 60 条，按钮上标注剩余数量，展开完自动隐藏。条目仍完整输出在静态 HTML 中，站内搜索与 SEO 不受影响，也没有分页 URL。目录排序在 `site/src/lib/data.ts` 的 `compareByActivity` 统一处理：活跃优先，同状态内按最近文章日期倒序（无日期的排后），日期相同再按名称；首页可切换到按名称排序（`?sort=name`），状态分组不变。
- **最新文章时间线**采用静态分页：每页 60 篇，第 1 页是 `/latest/`，之后是 `/latest/page/2/`、`/latest/page/3/`……第 1 页带 canonical 可被索引；第 2 页起为 `noindex,follow`（保留 `<link rel="prev/next">` 和普通分页链接供抓取），不进入 sitemap。底部提供上一页 / 下一页与页码跳转（首页、末页及当前页前后各 2 页，其余用省略号折叠）。

| 页面 | 列表 | 分页方式 |
| --- | --- | --- |
| `/` 首页 | 博客目录（活跃 / 疑似失效 / 全部） | 渐进加载 60 条/次；默认按「最近更新」倒序，可切「名称」（`?sort=name`）；搜索或切换状态/排序时重置为前 60 条，计数显示「匹配 N 个 · 已显示 M 个」 |
| `/latest/` | 最新文章时间线（全部文章，当前 27075 篇 → 452 页） | 静态分页 60 篇/页，URL 为 `/latest/` 与 `/latest/page/N/`；第 2 页起 `noindex,follow`，页码与上一页/下一页均为普通链接（无需 JS） |
| `/tags/` | 全部标签（920 个，按博客数降序） | 渐进加载 60 条/次 |
| `/tags/[slug]/` | 某标签下的博客列表 | 渐进加载 60 条/次；页面上方的「最近文章」（最多 10 篇）不参与分页 |
| `/b/[slug]/` 博客详情 | 该博客最近文章 | 固定最多 8 篇（`blogPosts.json` 上限），不分页，底部链接到 `/latest/` |

### 导出产物

- `blogs.json`：博客目录与抓取状态（`lastOkAt`、`latestPostAt`、`crawlError`）。
- `posts.json`：时间线元信息（生成时间、文章总数、已抓取博客数、时间线条数、分片数与每片篇数）。
- `posts/shard-0001.json`、`shard-0002.json`……：全部可展示文章，按有效发布时间倒序（发布时间晚于当前时间 48 小时以上的异常值会回退为抓取时间），每片 500 篇；隐藏博客的文章不导出。每次导出会先清理旧分片，避免文章减少后残留。
- `blogPosts.json`：每个博客最近 8 篇文章（仅用于构建详情页）。
- `feed.opml`：可导入阅读器的订阅列表（活跃且有 RSS 的博客，含本地收录）。
- `feed.xml`：站点级 RSS 2.0，聚合最新 100 篇文章（标题、原文链接、发布时间、所属博客及站内博客页 `source`）；隐藏博客与无有效链接的条目不会进入。站点所有页面 `<head>` 带 RSS autodiscovery，页脚与 `/latest/` 也有订阅入口。
- `sitemap.xml`：由 Astro 在每次构建时按规则自动生成，**不需要也不应手动维护 URL 清单**，条数随数据自动变化。规则：只主动提交——5 个核心入口（`/`、`/latest/`、`/tags/`、`/submit/`、`/about/`）+ 活跃且最近一篇文章在 `BLOG_FRESH_DAYS`（365 天，见 `consts.ts`）内的博客页；365 天窗口以构建时刻为基准自动滚动。不提交：全部标签页（列表页，靠 `/tags/` 与站内链接发现）、`/latest/page/2/` 起的时间线深分页、疑似失效 / 长期未更新 / 尚无文章的博客页（仍可访问、可被抓取，只是不主动推送）。`robots.txt` 指向它。`npm run build` 末尾会自动运行 `site/scripts/check-sitemap.mjs` 校验产物是否符合上述规则（规则常量从 `consts.ts` 读取），不符合则构建失败；要调门槛只需改 `consts.ts` 里的 `BLOG_FRESH_DAYS`。

### SEO 与分享

- `<head>` 统一输出 title / description / canonical / robots（默认 `index,follow,max-image-preview:large`）、Open Graph（`og:locale`、`og:image` 1200×630 默认分享图 `/og.png`）与 Twitter Card（`summary_large_image`）。以下页面为 `noindex,follow` 且不输出 canonical 与 JSON-LD：404 页、博客数少于 `MIN_TAG_BLOGS`（默认 3，见 `consts.ts`）的薄标签页、`/latest/page/2/` 起的时间线深分页——保留链接让爬虫继续发现内容，但避免大量近似重复页进入索引。
- JSON-LD（Schema.org）构建期内联：首页输出 `WebSite`（含 `?q={search_term_string}` 的 SearchAction）+ `Organization` + `CollectionPage`；博客、标签、最新文章、投稿、关于页输出 `WebPage` / `CollectionPage` / `AboutPage` + `BreadcrumbList`；标签页与时间线附加 `ItemList`（标签页取前 60 个，时间线取当前页 60 篇）。
- 首页搜索支持 `/?q=关键词` 直达，输入时同步到地址栏，可作为 SearchAction 目标。
- `sitemap.xml` 每条 URL 带 `lastmod`：博客页取最近文章 / 最近成功抓取 / 首次收录的日期；`/latest/` 与首页取全站最新日期；`/submit/` 与 `/about/` 省略 `lastmod`。
- 图标与标志：`favicon.svg` 为标志源文件（墨色圆角方块内，纸白与暖赭两条路在中间汇合、向上延伸为同一条路，取「同路」之意）；页头、`apple-touch-icon`（`icon-192.png`）、Organization logo（`icon-512.png`）与分享图 `og.png` 均由它派生。

## 后续计划（P4）

- 线上部署与自定义域名接入：域名 `sameway.org` 已解析但站点尚未正常返回（Pages 需部署成功并绑定域名）；投稿的 GitHub Issue 与邮件入口已配置（`SITE_REPO` / `CONTACT_EMAIL`），GitHub Actions 定时更新与在线审核已配置。
- 审核结果通知（邮件 / Webhook），以及 `review pull` 的增量拉取与标签同步。
- 增长向功能：博客认领、自选标签、精选专题页、按标签的独立 RSS。

## 许可与署名

名单数据来自上游仓库，遵循 MIT 许可并保留署名；本站与上游无隶属关系。站点页脚与 `/about/` 已包含来源说明。
