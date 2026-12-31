# 独立博客导航（bloglist）

从 [timqian/chinese-independent-blogs](https://github.com/timqian/chinese-independent-blogs) 每日同步名单的中文独立博客目录站。
数据层自持（SQLite 单一事实源），站点是纯静态页面，后续可平滑接入本地收录与 RSS 抓取。

当前阶段：**P0 目录站**（上游同步 + 列表/标签/详情页 + 搜索筛选 + OPML 导出）。
RSS 抓取与投稿入口尚未实现；数据库已预留 `posts`、`submissions`、`blog_overrides` 表以及 `source = local`。

## 目录结构

```
cmd/bloglist/           Go CLI：sync（拉取+合并+导出）、export、stats
internal/model/         共享数据结构
internal/upstream/      上游 CSV / README 解析、URL 归一化、标签拆分
internal/store/         SQLite 建表、快照记录、合并规则
internal/export/        导出 site/src/data/blogs.json 与 site/public/feed.opml
data/blogs.db           SQLite 单一事实源（gitignored，注意备份）
data/snapshots/         上游原始文件快照，仅内容变化时写入（gitignored）
site/                   Astro 静态站
  src/consts.ts         站点名、标语、描述（改名改这里）
  src/data/blogs.json   生成产物（需提交）
  public/feed.opml      生成产物（需提交）
```

## 快速开始

前置：Go 1.24+、Node 22+。

```sh
# 1. 拉取上游、合并进 SQLite、导出站点数据
go run ./cmd/bloglist sync

# 2. 构建静态站（产物在 site/dist）
cd site && npm install && npm run build

# 3. 本地预览
npx astro preview        # http://localhost:4321
# 或开发模式（直接读取已导出的 blogs.json，不会自动同步）
npm run dev
```

## 常用命令

| 命令 | 作用 |
| --- | --- |
| `go run ./cmd/bloglist sync` | 拉取上游 CSV + README → 写入 SQLite → 导出站点数据（日常只用这一条） |
| `go run ./cmd/bloglist export` | 不联网，按现有数据库重新导出 |
| `go run ./cmd/bloglist stats` | 查看数据库内的数量统计 |
| `go test ./...` | 运行解析与合并规则的单元测试 |

每日更新：

```sh
go run ./cmd/bloglist sync && (cd site && npm run build)
```

## 部署

### Cloudflare Pages（或 Vercel / Netlify 等静态托管）

1. 把仓库推到 GitHub，在 Pages 新建项目：Root directory 填 `site`，Build command 填 `npm run build`，Output directory 填 `dist`，环境变量 `NODE_VERSION=22`。
2. Pages 的构建只运行 Astro，**不跑 Go 同步**；`site/src/data/blogs.json` 与 `site/public/feed.opml` 随仓库提交即可。每天在本地或自己的服务器执行一次 `sync`，提交并推送后 Pages 自动重新构建。
3. 想全自动：在 VPS 的 crontab 里每天执行 `sync` + `npm run build`，再用 `npx wrangler pages deploy dist` 推送。

### 自己的 VPS

```sh
cd site && npm run build
# 把 site/dist 作为 Nginx / Caddy 的静态目录；定时任务同上
```

## 数据流与规则

上游 `blogs-original.csv` + `README.md` → 解析归一化 → SQLite → 导出 `blogs.json` / `feed.opml` → Astro 构建。

- 上游 CSV 表头带前导空格、可能含 BOM/CRLF、无 RSS 时写 `None`，解析时均已做容错；`Address` 归一化为域名（小写、去 `www.`）作为 `url_key` 去重键，`id` 首次入库分配后不再变化。
- 活跃/疑似失效状态不在 CSV 里，而是来自 README 的两张表：活跃 1258 条、疑似失效 440 条（附失败原因）。CSV 中不在任一列表的记为「状态未知」，上游消失的记为「上游已移除」且不物理删除。
- 标签按分号拆分并做大小写不敏感去重（1698 条原始数据 → 920 个标签）；OPML 只包含活跃且有 RSS 的 1110 条。
- 上游内容不变时不会重复写快照，同步是幂等的。

### 合并规则（为本地收录预留）

| 场景 | 行为 |
| --- | --- |
| 上游新增一行 | `url_key` 不存在才插入，`source = upstream`；已存在则只补字段 |
| 本地已收录同域名 | 保留 `source = local` 与本地名称/标签，只更新上游状态 |
| 上游删了一行 | 标 `upstream_state = removed`，不物理删除，页面保留存档 |
| 上游改名 / 改 RSS / 改标签 | 更新上游字段；本地 `blog_overrides` 里的字段优先 |
| 本地投稿通过（P1） | 写入 `source = local`，与上游同一张表、同一套去重键 |

## 后续计划（P1）

- **RSS 抓取**：分级频率、条件请求（ETag / Last-Modified）、并发与失败退避，写入 `posts` 表，站点加「最新文章」。
- **本地投稿与覆盖**：`submissions` 审核后入库；`blog_overrides` 支持改名称、标签、隐藏，并把编辑入口做出来。

## 许可与署名

名单数据来自上游仓库，遵循 MIT 许可并保留署名；本站与上游无隶属关系。站点页脚与 `/about/` 已包含来源说明。
