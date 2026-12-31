export const SITE_TITLE = '同路';
export const SITE_NAME_EN = 'SameWay';
export const SITE_URL = 'https://sameway.org';
export const SITE_TAGLINE = '写博客的人，都在同一条路上。';
export const SITE_DESCRIPTION =
  '同路（SameWay）是一个中文独立博客目录：按名称、域名与标签找到仍在认真写字的个人博客，浏览最新文章，一键导出 OPML。';
export const UPSTREAM_REPO = 'https://github.com/timqian/chinese-independent-blogs';

// 站点自己的代码仓库（owner/name）。配置后 /submit/ 会显示「在 GitHub 上提交」按钮，
// 生成的 Issue 标题以「[收录]」开头；配合 `bloglist review pull -repo owner/name` 导入审核队列。
export const SITE_REPO = 'save-soul/bloglist';

// 可选：公开的联系邮箱，用于没有 GitHub 账号的投稿人发送投稿内容。
export const CONTACT_EMAIL = 'withzeal@outlook.com';

// 每页条数：首页/标签页渐进加载每次展开的博客数，也是 /latest/ 时间线静态分页的每页篇数。
export const PAGE_SIZE = 60;

// 标签页可索引门槛：少于该博客数的标签页视为薄内容（noindex,follow，不进 sitemap）。
export const MIN_TAG_BLOGS = 3;

// 博客详情页进 sitemap 的新鲜度门槛：活跃且最近一篇文章在 N 天内（参考同类目录站只推活跃博客）。
export const BLOG_FRESH_DAYS = 365;
