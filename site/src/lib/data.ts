import raw from '../data/blogs.json';

export type BlogStatus = 'active' | 'dead' | 'removed' | 'unknown';

export interface Blog {
  id: number;
  slug: string;
  name: string;
  url: string;
  host: string;
  feed?: string;
  tags: string[];
  status: BlogStatus;
  failReason?: string;
  source: 'upstream' | 'local';
  firstSeen: string;
  lastOkAt?: string;
  latestPostAt?: string;
  crawlError?: string;
  featured?: boolean;
}

interface RawData {
  generatedAt: string;
  upstream: string;
  license: string;
  blogs: Blog[];
}

const data = raw as unknown as RawData;

export const generatedAt: string = data.generatedAt;
export const upstreamRepo: string = data.upstream;

const collator = new Intl.Collator('zh-Hans-CN', {
  sensitivity: 'base',
  numeric: true,
  ignorePunctuation: true,
});

export const blogs: Blog[] = data.blogs
  .slice()
  .sort((a, b) => collator.compare(a.name, b.name));

export const activeBlogs = blogs.filter((b) => b.status === 'active');
export const deadBlogs = blogs.filter((b) => b.status === 'dead');
export const otherBlogs = blogs.filter((b) => b.status !== 'active' && b.status !== 'dead');

export const STATUS_LABEL: Record<BlogStatus, string> = {
  active: '活跃',
  dead: '疑似失效',
  removed: '上游已移除',
  unknown: '状态未知',
};

export function formatDateTime(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  const p = (n: number) => String(n).padStart(2, '0');
  return `${d.getUTCFullYear()}-${p(d.getUTCMonth() + 1)}-${p(d.getUTCDate())} ${p(d.getUTCHours())}:${p(
    d.getUTCMinutes()
  )} UTC`;
}

export function formatDate(iso: string): string {
  return iso.slice(0, 10);
}
