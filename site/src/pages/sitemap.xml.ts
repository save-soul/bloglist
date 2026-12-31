import type { APIRoute } from 'astro';
import { blogs, generatedAt } from '../lib/data';
import { SITE_URL, BLOG_FRESH_DAYS } from '../consts';

// 构建时生成 /sitemap.xml。sitemap 是「内容目录」而非「网址列表」，只主动提交值得收录的页面：
//   - 核心入口：首页、/latest/、/tags/、/submit/、/about/
//   - 博客页：仅「活跃且最近一篇文章在 BLOG_FRESH_DAYS 天内」的博客
// 不提交：
//   - 所有标签页（列表页，靠 /tags/ 与站内链接发现；薄标签页本身已 noindex,follow）
//   - /latest/page/2/ 起的深分页（已 noindex,follow，靠上一页 / 下一页链接发现）
//   - 疑似失效、长期未更新或无文章的博客页（仍可访问、可被抓取，只是不主动推送）
// lastmod 按页面实际内容计算（博客页取最近抓取 / 文章日期，标签页取组内最新）。
//
// 规则完全自动：每次 Astro 构建（含 Actions 推送数据后的 Pages 重建）都按上面的规则
// 重新筛选博客，365 天窗口以构建时刻为基准自动滚动；不需要、也不要手动维护 URL 清单。
// 唯一可调参数是 consts.ts 里的 BLOG_FRESH_DAYS（改门槛只改这一处）。

interface Entry {
  loc: string;
  priority: string;
  lastmod?: string;
}

function day(iso?: string): string | undefined {
  return iso && iso.length >= 10 ? iso.slice(0, 10) : undefined;
}

function latestDay(values: (string | undefined)[]): string | undefined {
  return values
    .filter((v): v is string => Boolean(v))
    .sort()
    .pop();
}

function escapeXml(s: string): string {
  return s
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&apos;');
}

export const GET: APIRoute = () => {
  const base = SITE_URL.replace(/\/+$/, '');
  const generatedDay = day(generatedAt);
  // 窗口以构建时刻为基准自动滚动（不依赖导出时间：即使数据长期未更新，陈旧博客也会自动退出）。
  const now = Date.now();
  const freshCutoff = now - BLOG_FRESH_DAYS * 24 * 60 * 60 * 1000;
  const isFresh = (b: (typeof blogs)[number]): boolean => {
    if (b.status !== 'active' || !b.latestPostAt) return false;
    const t = Date.parse(b.latestPostAt);
    return Number.isFinite(t) && t >= freshCutoff;
  };

  const blogLast = new Map(
    blogs.map((b) => [
      b.slug,
      latestDay([day(b.latestPostAt), day(b.lastOkAt), day(b.firstSeen)]),
    ])
  );
  const newestDay = latestDay([...blogLast.values(), generatedDay]);

  const entries: Entry[] = [
    { loc: '/', priority: '1.0', lastmod: newestDay },
    { loc: '/latest/', priority: '0.9', lastmod: newestDay },
    { loc: '/tags/', priority: '0.6', lastmod: generatedDay },
    { loc: '/submit/', priority: '0.4' },
    { loc: '/about/', priority: '0.3' },
  ];
  for (const b of blogs) {
    if (!isFresh(b)) continue;
    entries.push({ loc: `/b/${b.slug}/`, priority: '0.6', lastmod: blogLast.get(b.slug) });
  }

  const xml = entries
    .map((e) => {
      const parts = [`<loc>${escapeXml(base + encodeURI(e.loc))}</loc>`];
      if (e.lastmod) parts.push(`<lastmod>${e.lastmod}</lastmod>`);
      parts.push(`<priority>${e.priority}</priority>`);
      return `  <url>${parts.join('')}</url>`;
    })
    .join('\n');
  const body = `<?xml version="1.0" encoding="UTF-8"?>\n<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">\n${xml}\n</urlset>\n`;
  return new Response(body, {
    headers: { 'Content-Type': 'application/xml; charset=utf-8' },
  });
};
