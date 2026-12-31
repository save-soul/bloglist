// 校验构建产物 site/dist/sitemap.xml 是否符合自动生成规则，防止以后改坏规则或误手动编辑。
// 在 `npm run build` 末尾自动执行；校验失败会让构建失败（Pages / Actions 能第一时间发现）。
// 脚本放在 site/ 内，保证 Pages 以 Root directory = site 构建时也能找到。
//
// 规则（与 site/src/pages/sitemap.xml.ts 一致）：
//   1. 只含 5 个核心入口：/、/latest/、/tags/、/submit/、/about/
//   2. 只含「活跃且最近一篇文章在 BLOG_FRESH_DAYS 天内」的博客页 /b/<slug>/
//   3. 不含标签子页（/tags/<slug>/）与时间线深分页（/latest/page/N/）
// 规则常量从 site/src/consts.ts 读取，避免两处写死。
import { readFileSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const site = resolve(dirname(fileURLToPath(import.meta.url)), '..');

const consts = readFileSync(resolve(site, 'src/consts.ts'), 'utf8');
const freshDaysMatch = consts.match(/BLOG_FRESH_DAYS\s*=\s*(\d+)/);
if (!freshDaysMatch) {
  console.error('sitemap 校验失败：无法从 consts.ts 读取 BLOG_FRESH_DAYS');
  process.exit(1);
}
const freshDays = Number(freshDaysMatch[1]);
const siteUrl = (consts.match(/SITE_URL\s*=\s*['"]([^'"]+)['"]/) || [])[1];
if (!siteUrl) {
  console.error('sitemap 校验失败：无法从 consts.ts 读取 SITE_URL');
  process.exit(1);
}
const base = siteUrl.replace(/\/+$/, '');

const xml = readFileSync(resolve(site, 'dist/sitemap.xml'), 'utf8');
const locs = [...xml.matchAll(/<loc>([^<]+)<\/loc>/g)].map((m) => m[1]);

const errors = [];
const corePaths = ['/', '/latest/', '/tags/', '/submit/', '/about/'];
const seen = new Set();
const blogSlugs = new Set();

for (const loc of locs) {
  if (seen.has(loc)) errors.push(`重复 URL：${loc}`);
  seen.add(loc);
  if (!loc.startsWith(base + '/')) {
    errors.push(`域名不符：${loc}`);
    continue;
  }
  const path = loc.slice(base.length);
  if (path.startsWith('/tags/') && path !== '/tags/') {
    errors.push(`不应包含标签子页：${loc}`);
  }
  if (path.startsWith('/latest/page/')) {
    errors.push(`不应包含时间线深分页：${loc}`);
  }
  const m = path.match(/^\/b\/([^/]+)\/$/);
  if (m) blogSlugs.add(m[1]);
}

for (const p of corePaths) {
  if (!seen.has(base + p)) errors.push(`缺少核心入口：${base + p}`);
}

// 重新按规则计算期望的博客页集合
const data = JSON.parse(readFileSync(resolve(site, 'src/data/blogs.json'), 'utf8'));
const cutoff = Date.now() - freshDays * 24 * 60 * 60 * 1000;
const DAY = 24 * 60 * 60 * 1000;
const expected = new Set();
const borderline = new Set(); // 距门槛 1 天内的博客：构建与校验时刻差可能造成边界抖动，不判错
for (const b of data.blogs) {
  if (b.status !== 'active' || !b.latestPostAt) continue;
  const t = Date.parse(b.latestPostAt);
  if (!Number.isFinite(t)) continue;
  if (t >= cutoff) expected.add(b.slug);
  else if (cutoff - t < DAY) borderline.add(b.slug);
}
for (const slug of blogSlugs) {
  if (!expected.has(slug) && !borderline.has(slug)) {
    errors.push(`博客页不符合规则（非活跃或超过 ${freshDays} 天未更新）：/b/${slug}/`);
  }
}
for (const slug of expected) {
  if (!blogSlugs.has(slug)) errors.push(`缺少符合条件的博客页：/b/${slug}/`);
}

if (errors.length > 0) {
  console.error(`sitemap 校验失败（${errors.length} 项）：`);
  for (const e of errors.slice(0, 20)) console.error(`  - ${e}`);
  if (errors.length > 20) console.error(`  … 其余 ${errors.length - 20} 项省略`);
  process.exit(1);
}
console.log(`sitemap 校验通过：${locs.length} 条（5 个核心入口 + ${blogSlugs.size} 个近 ${freshDays} 天有文章的活跃博客）`);
