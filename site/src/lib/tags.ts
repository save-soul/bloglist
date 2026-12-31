import { blogs, type Blog } from './data';

export interface TagGroup {
  slug: string;
  tag: string;
  blogs: Blog[];
}

export function tagSlug(tag: string): string {
  const s = tag
    .trim()
    .toLowerCase()
    .replace(/[\\/#?%&"'<>]+/g, ' ')
    .replace(/\s+/g, '-')
    .replace(/-+/g, '-')
    .replace(/^-+|-+$/g, '');
  return s || 'tag';
}

function build(): TagGroup[] {
  const byKey = new Map<string, { tag: string; blogs: Blog[] }>();
  for (const b of blogs) {
    for (const t of b.tags) {
      const key = t.toLowerCase();
      let g = byKey.get(key);
      if (!g) {
        g = { tag: t, blogs: [] };
        byKey.set(key, g);
      }
      if (!g.blogs.includes(b)) g.blogs.push(b);
    }
  }

  const groups: TagGroup[] = [];
  const used = new Map<string, string>();
  const keys = [...byKey.keys()].sort();
  for (const key of keys) {
    const g = byKey.get(key)!;
    const base = tagSlug(g.tag);
    let slug = base;
    let i = 2;
    while (used.has(slug) && used.get(slug) !== key) {
      slug = `${base}-${i++}`;
    }
    used.set(slug, key);
    groups.push({ slug, tag: g.tag, blogs: g.blogs });
  }

  groups.sort((a, b) => b.blogs.length - a.blogs.length || a.tag.localeCompare(b.tag, 'zh-Hans-CN'));
  return groups;
}

export const tagGroups: TagGroup[] = build();

export const slugByTag: Map<string, string> = new Map(
  tagGroups.map((g) => [g.tag.toLowerCase(), g.slug])
);

export function tagHref(tag: string): string {
  const slug = slugByTag.get(tag.toLowerCase()) ?? tagSlug(tag);
  return `/tags/${slug}/`;
}
