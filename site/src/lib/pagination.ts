// 最新文章时间线的静态分页工具（第 1 页为 /latest/，之后为 /latest/page/N/）。

export function latestPageHref(page: number): string {
  return page <= 1 ? '/latest/' : `/latest/page/${page}/`;
}

export function pageCount(total: number, size: number): number {
  return Math.max(1, Math.ceil(total / size));
}

// 生成页码序列：首页、末页与当前页附近若干页，中间用 null 表示省略号。
export function pagerItems(current: number, total: number): (number | null)[] {
  if (total <= 9) {
    return Array.from({ length: total }, (_, i) => i + 1);
  }
  const wanted = new Set<number>([
    1,
    total,
    current,
    current - 2,
    current - 1,
    current + 1,
    current + 2,
  ]);
  const nums = [...wanted].filter((n) => n >= 1 && n <= total).sort((a, b) => a - b);
  const out: (number | null)[] = [];
  let prev = 0;
  for (const n of nums) {
    if (n - prev > 1) out.push(null);
    out.push(n);
    prev = n;
  }
  return out;
}
