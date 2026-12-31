import type { APIRoute } from 'astro';
import { blogs, generatedAt } from '../lib/data';
import { tagGroups } from '../lib/tags';
import { allPosts } from '../lib/posts';
import { latestPageHref, pageCount } from '../lib/pagination';
import { SITE_URL, PAGE_SIZE } from '../consts';

// 构建时生成 /sitemap.xml：首页、聚合页、时间线分页、全部标签页与博客详情页。
// 使用 Astro 构建期的 blogs、tagGroups 与 allPosts，slug 与页面路由天然保持一致。
// lastmod 按页面实际内容计算（博客页取最近抓取 / 文章日期，时间线分页取该页最后一篇的日期）。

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
  const postDay = (i: number): string | undefined => {
    const p = allPosts[i];
    return p ? day(p.publishedAt || p.fetchedAt) : undefined;
  };
  const newestPostDay = postDay(0);
  const totalPages = pageCount(allPosts.length, PAGE_SIZE);

  const blogLast = new Map(
    blogs.map((b) => [
      b.slug,
      latestDay([day(b.latestPostAt), day(b.lastOkAt), day(b.firstSeen)]),
    ])
  );
  const tagLast = new Map(
    tagGroups.map((g) => [
      g.slug,
      latestDay(g.blogs.map((b) => blogLast.get(b.slug))),
    ])
  );

  const entries: Entry[] = [
    { loc: '/', priority: '1.0', lastmod: latestDay([newestPostDay, generatedDay]) },
    { loc: '/latest/', priority: '0.9', lastmod: latestDay([newestPostDay, generatedDay]) },
  ];
  for (let p = 2; p <= totalPages; p++) {
    const lastIdx = Math.min(p * PAGE_SIZE, allPosts.length) - 1;
    entries.push({ loc: latestPageHref(p), priority: '0.4', lastmod: postDay(lastIdx) });
  }
  entries.push(
    { loc: '/tags/', priority: '0.6', lastmod: generatedDay },
    { loc: '/submit/', priority: '0.4' },
    { loc: '/about/', priority: '0.3' }
  );
  for (const g of tagGroups) {
    entries.push({ loc: `/tags/${g.slug}/`, priority: '0.5', lastmod: tagLast.get(g.slug) });
  }
  for (const b of blogs) {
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
