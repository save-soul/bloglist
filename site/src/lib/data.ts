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

// 状态优先：活跃在前，其次疑似失效，最后其余；同状态内按最近更新倒序（无更新日期的排后），再按名称。
const STATUS_RANK: Record<BlogStatus, number> = { active: 0, dead: 1, removed: 2, unknown: 2 };

function latestTime(b: Blog): number {
  const t = b.latestPostAt ? Date.parse(b.latestPostAt) : NaN;
  return Number.isNaN(t) ? 0 : t;
}

export function compareByActivity(a: Blog, b: Blog): number {
  const sa = STATUS_RANK[a.status] ?? 2;
  const sb = STATUS_RANK[b.status] ?? 2;
  if (sa !== sb) return sa - sb;
  const ta = latestTime(a);
  const tb = latestTime(b);
  if (ta !== tb) return tb - ta;
  return collator.compare(a.name, b.name);
}

export const blogs: Blog[] = data.blogs.slice().sort(compareByActivity);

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
