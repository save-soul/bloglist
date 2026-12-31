import type { APIRoute } from 'astro';
import { blogs, generatedAt } from '../lib/data';
import { tagGroups } from '../lib/tags';
import { allPosts } from '../lib/posts';
import { latestPageHref, pageCount } from '../lib/pagination';
import { SITE_URL, PAGE_SIZE } from '../consts';

// 构建时生成 /sitemap.xml：首页、聚合页、时间线分页、全部标签页与博客详情页。
// 使用 Astro 构建期的 blogs、tagGroups 与 allPosts，slug 与页面路由天然保持一致。
export const GET: APIRoute = () => {
  const base = SITE_URL.replace(/\/+$/, '');
  const lastmod = generatedAt.slice(0, 10);
  const timelinePages = Array.from(
    { length: Math.max(0, pageCount(allPosts.length, PAGE_SIZE) - 1) },
    (_, i) => ({ loc: latestPageHref(i + 2), priority: '0.5' })
  );
  const entries: { loc: string; priority: string }[] = [
    { loc: '/', priority: '1.0' },
    { loc: '/latest/', priority: '0.9' },
    ...timelinePages,
    { loc: '/tags/', priority: '0.6' },
    { loc: '/submit/', priority: '0.4' },
    { loc: '/about/', priority: '0.3' },
    ...tagGroups.map((g) => ({ loc: `/tags/${g.slug}/`, priority: '0.5' })),
    ...blogs.map((b) => ({ loc: `/b/${b.slug}/`, priority: '0.6' })),
  ];
  const xml = entries
    .map(
      (e) =>
        `  <url><loc>${base}${encodeURI(e.loc).replace(/&/g, '&amp;')}</loc><lastmod>${lastmod}</lastmod><priority>${e.priority}</priority></url>`
    )
    .join('\n');
  const body = `<?xml version="1.0" encoding="UTF-8"?>\n<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">\n${xml}\n</urlset>\n`;
  return new Response(body, {
    headers: { 'Content-Type': 'application/xml; charset=utf-8' },
  });
};
