import {
  SITE_TITLE,
  SITE_NAME_EN,
  SITE_URL,
  SITE_DESCRIPTION,
  SITE_REPO,
} from '../consts';

// 站点级 SEO 常量与 JSON-LD 构造工具（构建期使用，最终内联进静态 HTML）。

export const SITE_ORIGIN = SITE_URL.replace(/\/+$/, '');
export const SITE_FULL_NAME = `${SITE_TITLE} ${SITE_NAME_EN}`;
export const DEFAULT_OG_IMAGE = '/og.png';
export const OG_IMAGE_WIDTH = 1200;
export const OG_IMAGE_HEIGHT = 630;
export const OG_IMAGE_ALT = `${SITE_FULL_NAME} · 中文独立博客目录`;

export const WEBSITE_ID = `${SITE_ORIGIN}/#website`;
export const ORGANIZATION_ID = `${SITE_ORIGIN}/#organization`;

export function absoluteUrl(path: string): string {
  if (/^https?:\/\//i.test(path)) return path;
  return `${SITE_ORIGIN}${path.startsWith('/') ? path : `/${path}`}`;
}

// JSON.stringify 后转义 `<`，避免内容里的 `</script>` 提前闭合脚本标签。
export function serializeJsonLd(data: unknown): string {
  return JSON.stringify(data).replace(/</g, '\\u003c');
}

export function graph(nodes: Record<string, unknown>[]) {
  return { '@context': 'https://schema.org', '@graph': nodes };
}

export function websiteNode(): Record<string, unknown> {
  return {
    '@type': 'WebSite',
    '@id': WEBSITE_ID,
    url: `${SITE_ORIGIN}/`,
    name: SITE_FULL_NAME,
    alternateName: [SITE_TITLE, SITE_NAME_EN],
    description: SITE_DESCRIPTION,
    inLanguage: 'zh-CN',
    publisher: { '@id': ORGANIZATION_ID },
    potentialAction: {
      '@type': 'SearchAction',
      target: {
        '@type': 'EntryPoint',
        urlTemplate: `${SITE_ORIGIN}/?q={search_term_string}`,
      },
      'query-input': 'required name=search_term_string',
    },
  };
}

export function organizationNode(): Record<string, unknown> {
  const node: Record<string, unknown> = {
    '@type': 'Organization',
    '@id': ORGANIZATION_ID,
    name: SITE_FULL_NAME,
    alternateName: SITE_TITLE,
    url: `${SITE_ORIGIN}/`,
    logo: {
      '@type': 'ImageObject',
      url: absoluteUrl('/icon-512.png'),
      width: 512,
      height: 512,
    },
  };
  const repo = SITE_REPO.trim();
  if (repo) node.sameAs = [`https://github.com/${repo}`];
  return node;
}

interface WebPageOptions {
  path: string;
  name: string;
  description: string;
  type?: 'WebPage' | 'CollectionPage' | 'AboutPage';
  breadcrumb?: boolean;
  mainEntity?: Record<string, unknown>;
}

export function webPageNode(opts: WebPageOptions): Record<string, unknown> {
  const url = absoluteUrl(opts.path);
  const node: Record<string, unknown> = {
    '@type': opts.type ?? 'WebPage',
    '@id': `${url}#webpage`,
    url,
    name: opts.name,
    description: opts.description,
    isPartOf: { '@id': WEBSITE_ID },
    inLanguage: 'zh-CN',
  };
  if (opts.breadcrumb) {
    node.breadcrumb = { '@id': `${url}#breadcrumb` };
  }
  if (opts.mainEntity) {
    node.mainEntity = opts.mainEntity;
  }
  return node;
}

export interface Crumb {
  name: string;
  path: string;
}

export function breadcrumbNode(path: string, items: Crumb[]): Record<string, unknown> {
  const url = absoluteUrl(path);
  return {
    '@type': 'BreadcrumbList',
    '@id': `${url}#breadcrumb`,
    itemListElement: items.map((it, i) => ({
      '@type': 'ListItem',
      position: i + 1,
      name: it.name,
      item: absoluteUrl(it.path),
    })),
  };
}

export interface ListItemLike {
  name: string;
  url: string;
}

export function itemListNode(opts: {
  path: string;
  name: string;
  items: ListItemLike[];
  startPosition?: number;
}): Record<string, unknown> {
  const start = opts.startPosition ?? 1;
  const url = absoluteUrl(opts.path);
  return {
    '@type': 'ItemList',
    '@id': `${url}#itemlist`,
    name: opts.name,
    numberOfItems: opts.items.length,
    itemListOrder: 'https://schema.org/ItemListOrderAscending',
    itemListElement: opts.items.map((it, i) => ({
      '@type': 'ListItem',
      position: start + i,
      name: it.name,
      url: it.url,
    })),
  };
}

export { SITE_DESCRIPTION };
