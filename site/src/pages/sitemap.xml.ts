import type { APIRoute } from 'astro';
import { blogs, generatedAt } from '../lib/data';
import { tagGroups } from '../lib/tags';
import { SITE_URL, MIN_TAG_BLOGS } from '../consts';

// 构建时生成 /sitemap.xml。只主动提交「值得收录」的页面，避免把大量薄内容 / 分页链接
// 一股脑推给搜索引擎：
//   - 核心页：首页、/latest/（仅第 1 页）、/tags/、/submit/、/about/
//   - 标签页：仅博客数 >= MIN_TAG_BLOGS 的标签（更少的标签页 noindex,follow）
//   - 博客页：仅 state 为 active 的博客（疑似失效的博客页仍可访问并站内可抓取，但不主动提交）
//   - 不含 /latest/page/N/（N >= 2）：这些页已 noindex,follow，靠上一页 / 下一页链接被发现
// lastmod 按页面实际内容计算（博客页取最近抓取 / 文章日期，标签页取组内最新）。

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

  const blogLast = new Map(
    blogs.map((b) => [
      b.slug,
      latestDay([day(b.latestPostAt), day(b.lastOkAt), day(b.firstSeen)]),
    ])
  );
  const newestDay = latestDay([...blogLast.values(), generatedDay]);
  const tagLast = new Map(
    tagGroups.map((g) => [
      g.slug,
      latestDay(g.blogs.map((b) => blogLast.get(b.slug))),
    ])
  );

  const entries: Entry[] = [
    { loc: '/', priority: '1.0', lastmod: newestDay },
    { loc: '/latest/', priority: '0.9', lastmod: newestDay },
    { loc: '/tags/', priority: '0.6', lastmod: generatedDay },
    { loc: '/submit/', priority: '0.4' },
    { loc: '/about/', priority: '0.3' },
  ];
  for (const g of tagGroups) {
    if (g.blogs.length < MIN_TAG_BLOGS) continue;
    entries.push({ loc: `/tags/${g.slug}/`, priority: '0.5', lastmod: tagLast.get(g.slug) });
  }
  for (const b of blogs) {
    if (b.status !== 'active') continue;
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
