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
  latest: LatestPost[];
}

const data = rawPosts as unknown as PostsData;

export const totalPosts: number = data.totalPosts;
export const crawledBlogs: number = data.crawledBlogs;
export const latestPosts: LatestPost[] = data.latest;
export const postsByBlog: Record<string, PostBrief[]> = rawBlogPosts as unknown as Record<
  string,
  PostBrief[]
>;

export function postDate(iso: string): string {
  return iso ? iso.slice(0, 10) : '';
}
