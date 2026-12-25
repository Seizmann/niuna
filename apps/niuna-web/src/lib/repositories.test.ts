import { describe, expect, it } from "vitest";

import type { RepositorySettings } from "@/lib/api";
import {
  countByFilter,
  filterRepositories,
  pageNumbers,
  paginate,
} from "@/lib/repositories";

function repo(
  fullName: string,
  githubRepoId: number,
  active = true,
): RepositorySettings {
  return {
    id: `id-${githubRepoId}`,
    github_repo_id: githubRepoId,
    full_name: fullName,
    is_private: false,
    active,
    enabled: true,
    language: "en",
    ignore_paths: [],
    custom_instructions: null,
    installation_id: "inst-1",
    auto_fix: false,
    auto_approve: false,
    auto_merge: false,
  };
}

const REPOS = [
  repo("acme/widgets", 30),
  repo("acme/API", 10),
  repo("acme/legacy", 20, false),
  repo("beta/tools", 40, false),
];

describe("filterRepositories", () => {
  it("sorts by name case-insensitively by default", () => {
    const result = filterRepositories(REPOS, {
      query: "",
      filter: "all",
      sort: "name",
    });
    expect(result.map((r) => r.full_name)).toEqual([
      "acme/API",
      "acme/legacy",
      "acme/widgets",
      "beta/tools",
    ]);
  });

  it("sorts recent by GitHub id descending", () => {
    const result = filterRepositories(REPOS, {
      query: "",
      filter: "all",
      sort: "recent",
    });
    expect(result.map((r) => r.github_repo_id)).toEqual([40, 30, 20, 10]);
  });

  it("filters by active status", () => {
    const active = filterRepositories(REPOS, {
      query: "",
      filter: "active",
      sort: "name",
    });
    expect(active.map((r) => r.full_name)).toEqual([
      "acme/API",
      "acme/widgets",
    ]);
    const inactive = filterRepositories(REPOS, {
      query: "",
      filter: "inactive",
      sort: "name",
    });
    expect(inactive).toHaveLength(2);
    expect(inactive.every((r) => !r.active)).toBe(true);
  });

  it("searches full name case-insensitively and trims", () => {
    const result = filterRepositories(REPOS, {
      query: "  WID ",
      filter: "all",
      sort: "name",
    });
    expect(result.map((r) => r.full_name)).toEqual(["acme/widgets"]);
  });

  it("combines search and filter, and does not mutate the input", () => {
    const before = REPOS.map((r) => r.full_name);
    const result = filterRepositories(REPOS, {
      query: "acme",
      filter: "inactive",
      sort: "recent",
    });
    expect(result.map((r) => r.full_name)).toEqual(["acme/legacy"]);
    expect(REPOS.map((r) => r.full_name)).toEqual(before);
  });

  it("counts repositories per filter", () => {
    expect(countByFilter(REPOS)).toEqual({ all: 4, active: 2, inactive: 2 });
    expect(countByFilter([])).toEqual({ all: 0, active: 0, inactive: 0 });
  });
});

describe("paginate", () => {
  const items = Array.from({ length: 57 }, (_, i) => i + 1);

  it("slices the requested page with a 1-based range", () => {
    const page = paginate(items, 3, 25);
    expect(page.items).toEqual([51, 52, 53, 54, 55, 56, 57]);
    expect(page).toMatchObject({ page: 3, pageCount: 3, from: 51, to: 57, total: 57 });
  });

  it("clamps out-of-range pages instead of returning empty slices", () => {
    expect(paginate(items, 99, 10).page).toBe(6);
    expect(paginate(items, 0, 10).page).toBe(1);
    expect(paginate(items, -4, 10).items).toHaveLength(10);
  });

  it("handles an empty list", () => {
    expect(paginate([], 2, 10)).toEqual({
      items: [],
      page: 1,
      pageCount: 1,
      from: 0,
      to: 0,
      total: 0,
    });
  });

  it("supports the 10/25/50 page sizes", () => {
    expect(paginate(items, 1, 10).pageCount).toBe(6);
    expect(paginate(items, 1, 25).pageCount).toBe(3);
    expect(paginate(items, 1, 50).pageCount).toBe(2);
  });
});

describe("pageNumbers", () => {
  it("lists every page when there are few", () => {
    expect(pageNumbers(2, 5)).toEqual([1, 2, 3, 4, 5]);
    expect(pageNumbers(1, 1)).toEqual([1]);
  });

  it("windows around the current page with gaps", () => {
    expect(pageNumbers(6, 12)).toEqual([1, "…", 5, 6, 7, "…", 12]);
    expect(pageNumbers(1, 12)).toEqual([1, 2, "…", 12]);
    expect(pageNumbers(12, 12)).toEqual([1, "…", 11, 12]);
    expect(pageNumbers(3, 12)).toEqual([1, 2, 3, 4, "…", 12]);
  });
});
