// Client-side search / filter / sort / pagination for the
// repositories page.
//
// The dashboard API returns every repository of the selected
// installation in one response (no server pagination), so the page
// slices locally. Keeping the logic pure here makes it unit-testable
// and keeps the page component focused on rendering.

import type { RepositorySettings } from "@/lib/api";

export type RepositoryFilter = "all" | "active" | "inactive";
export type RepositorySort = "name" | "recent";

export interface RepositoryQuery {
  query: string;
  filter: RepositoryFilter;
  sort: RepositorySort;
}

export const PAGE_SIZES = [10, 25, 50] as const;
export type PageSize = (typeof PAGE_SIZES)[number];

export function countByFilter(
  repositories: RepositorySettings[],
): Record<RepositoryFilter, number> {
  const active = repositories.filter((repo) => repo.active).length;
  return {
    all: repositories.length,
    active,
    inactive: repositories.length - active,
  };
}

/**
 * Apply search + status filter + sort without mutating the input.
 *
 * "recent" orders by GitHub repository id descending: the API has no
 * timestamp per repository, and GitHub ids grow with creation time,
 * so the highest id is the most recently created repository.
 */
export function filterRepositories(
  repositories: RepositorySettings[],
  { query, filter, sort }: RepositoryQuery,
): RepositorySettings[] {
  const needle = query.trim().toLowerCase();
  const matched = repositories.filter((repo) => {
    if (filter === "active" && !repo.active) return false;
    if (filter === "inactive" && repo.active) return false;
    if (needle && !repo.full_name.toLowerCase().includes(needle)) {
      return false;
    }
    return true;
  });
  const byName = (a: RepositorySettings, b: RepositorySettings) =>
    a.full_name.localeCompare(b.full_name, undefined, {
      sensitivity: "base",
    });
  return matched.sort((a, b) =>
    sort === "recent"
      ? b.github_repo_id - a.github_repo_id || byName(a, b)
      : byName(a, b),
  );
}

export interface Page<T> {
  items: T[];
  /** Clamped to the valid range, so stale page state never breaks. */
  page: number;
  pageCount: number;
  /** 1-based inclusive range for "Showing X–Y of Z"; 0 when empty. */
  from: number;
  to: number;
  total: number;
}

export function paginate<T>(items: T[], page: number, pageSize: number): Page<T> {
  const total = items.length;
  const pageCount = Math.max(1, Math.ceil(total / pageSize));
  const clamped = Math.min(Math.max(1, Math.floor(page) || 1), pageCount);
  const start = (clamped - 1) * pageSize;
  const slice = items.slice(start, start + pageSize);
  return {
    items: slice,
    page: clamped,
    pageCount,
    from: total === 0 ? 0 : start + 1,
    to: start + slice.length,
    total,
  };
}

/**
 * Page numbers for the pager: always first/last plus a window around
 * the current page, with "…" gaps. E.g. (6, 12) → [1, "…", 5, 6, 7,
 * "…", 12].
 */
export function pageNumbers(
  current: number,
  pageCount: number,
): Array<number | "…"> {
  if (pageCount <= 7) {
    return Array.from({ length: pageCount }, (_, i) => i + 1);
  }
  const window = [current - 1, current, current + 1].filter(
    (page) => page > 1 && page < pageCount,
  );
  const pages: Array<number | "…"> = [1];
  if (window[0] > 2) pages.push("…");
  pages.push(...window);
  if (window[window.length - 1] < pageCount - 1) pages.push("…");
  pages.push(pageCount);
  return pages;
}
