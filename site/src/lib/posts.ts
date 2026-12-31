import rawPosts from '../data/posts.json';
import rawBlogPosts from '../data/blogPosts.json';

export interface LatestPost {
  blogSlug: string;
  blog: string;
  title: string;
  url: string;
  publishedAt: string;
  fetchedAt: string;
  date: string;
}

export interface PostBrief {
  title: string;
  url: string;
  publishedAt: string;
}

interface PostsData {
  generatedAt: string;
  totalPosts: number;
  crawledBlogs: number;
  timelinePosts: number;
  shardCount: number;
  shardSize: number;
}

const data = rawPosts as unknown as PostsData;

const shardModules = import.meta.glob('../data/posts/shard-*.json', { eager: true });

function loadShards(): LatestPost[] {
  const mods = shardModules as Record<string, { default: LatestPost[] }>;
  const keys = Object.keys(mods).sort();
  return keys.flatMap((k) => mods[k].default);
}

export const totalPosts: number = data.totalPosts;
export const crawledBlogs: number = data.crawledBlogs;
// 全量时间线（发布时间倒序）：由 posts/ 下按顺序导出的分片拼接而成。
export const allPosts: LatestPost[] = loadShards();
export const postsByBlog: Record<string, PostBrief[]> = rawBlogPosts as unknown as Record<
  string,
  PostBrief[]
>;

export function postDate(iso: string): string {
  return iso ? iso.slice(0, 10) : '';
}
