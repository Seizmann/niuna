"use client";

import { useEffect, useMemo, useRef, useState } from "react";

import { AutonomyToggles } from "@/components/autonomy-toggles";
import {
  ErrorPanel,
  NoInstallationPanel,
  SignInPrompt,
  useApiData,
  useDashboard,
} from "@/components/dashboard-provider";
import {
  EmptyState,
  SkeletonRows,
  StatusPill,
  useToast,
} from "@/components/dashboard-ui";
import {
  CheckIcon,
  ChevronLeftIcon,
  ChevronRightIcon,
  CloseIcon,
  FolderIcon,
  GithubIcon,
  LockIcon,
  SearchIcon,
} from "@/components/icons";
import {
  ApiError,
  fetchRepositories,
  patchRepository,
  type RepositorySettings,
  type ReviewLanguage,
} from "@/lib/api";
import {
  PAGE_SIZES,
  countByFilter,
  filterRepositories,
  pageNumbers,
  paginate,
  type PageSize,
  type RepositoryFilter,
  type RepositorySort,
} from "@/lib/repositories";
import type { AutonomyKey } from "@/lib/autonomy";
import { GITHUB_APP_URL } from "@/lib/site";

interface Draft {
  active: boolean;
  enabled: boolean;
  auto_fix: boolean;
  auto_approve: boolean;
  auto_merge: boolean;
  language: ReviewLanguage;
  ignorePaths: string;
  customInstructions: string;
}

function toDraft(repo: RepositorySettings): Draft {
  return {
    active: repo.active,
    enabled: repo.enabled,
    auto_fix: repo.auto_fix,
    auto_approve: repo.auto_approve,
    auto_merge: repo.auto_merge,
    language: repo.language,
    ignorePaths: repo.ignore_paths.join("\n"),
    customInstructions: repo.custom_instructions ?? "",
  };
}

const FILTERS: Array<{ key: RepositoryFilter; label: string }> = [
  { key: "all", label: "All" },
  { key: "active", label: "Active" },
  { key: "inactive", label: "Inactive" },
];

export default function RepositoriesPage() {
  const { selected, refresh } = useDashboard();
  const toast = useToast();
  const { data, loading, error, reload } = useApiData(
    fetchRepositories,
    selected?.id ?? null,
  );
  // Local overrides hold the saved copy of a repository until the
  // next fetch; the draft is keyed by repository so switching
  // selection derives a fresh draft without an effect.
  const [overrides, setOverrides] = useState<
    Record<string, RepositorySettings>
  >({});
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [draftState, setDraftState] = useState<{
    repoId: string;
    draft: Draft;
  } | null>(null);
  const [saveState, setSaveState] = useState<
    "idle" | "saving" | "saved" | "error"
  >("idle");
  const [saveError, setSaveError] = useState<string | null>(null);

  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<RepositoryFilter>("all");
  const [sort, setSort] = useState<RepositorySort>("name");
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState<PageSize>(10);

  // Reset the pager whenever the result set definition changes.
  const resetPage = () => setPage(1);

  const repos = useMemo(
    () => (data?.repositories ?? []).map((r) => overrides[r.id] ?? r),
    [data, overrides],
  );
  const counts = useMemo(() => countByFilter(repos), [repos]);
  const filtered = useMemo(
    () => filterRepositories(repos, { query, filter, sort }),
    [repos, query, filter, sort],
  );
  const pageData = paginate(filtered, page, pageSize);
  const repo = repos.find((r) => r.id === selectedId) ?? null;
  const draft =
    repo && draftState?.repoId === repo.id
      ? draftState.draft
      : repo
        ? toDraft(repo)
        : null;
  const dirty =
    repo && draft
      ? JSON.stringify(draft) !== JSON.stringify(toDraft(repo))
      : false;

  const closeDrawer = () => {
    setSelectedId(null);
    setSaveState("idle");
    setSaveError(null);
  };

  useEffect(() => {
    if (!selectedId) return;
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") closeDrawer();
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [selectedId]);

  if (loading && !data) {
    return (
      <section className="panel table-panel" aria-label="Installed repositories">
        <div className="table-panel-head">
          <h2>Installed repositories</h2>
          <p className="panel-sub">Loading repositories…</p>
        </div>
        <SkeletonRows rows={8} label="Loading repositories" />
      </section>
    );
  }
  if (error?.isUnauthorized) {
    return <SignInPrompt returnTo="/dashboard/repositories" />;
  }
  if (error) {
    return <ErrorPanel error={error} onRetry={reload} />;
  }
  if (!data?.installation) {
    return <NoInstallationPanel />;
  }
  // Autonomy toggles and slot limits follow the effective plan:
  // an active trial or Pro gift unlocks them even though the
  // stored plan stays free.
  const plan = data.effective_plan ?? data.installation.plan;
  const activeCount = counts.active;
  const searching = query.trim() !== "" || filter !== "all";

  const update = (patch: Partial<Draft>) => {
    if (!repo || !draft) return;
    setSaveState("idle");
    setSaveError(null);
    setDraftState({ repoId: repo.id, draft: { ...draft, ...patch } });
  };

  const save = async () => {
    if (!repo || !draft) return;
    setSaveState("saving");
    setSaveError(null);
    try {
      const { repository } = await patchRepository(repo.id, {
        active: draft.active,
        enabled: draft.enabled,
        language: draft.language,
        ignore_paths: draft.ignorePaths
          .split("\n")
          .map((line) => line.trim())
          .filter(Boolean),
        custom_instructions: draft.customInstructions || null,
        auto_fix: draft.auto_fix,
        auto_approve: draft.auto_approve,
        auto_merge: draft.auto_merge,
      });
      setOverrides((prev) => ({ ...prev, [repository.id]: repository }));
      setDraftState({ repoId: repository.id, draft: toDraft(repository) });
      setSaveState("saved");
      toast(`Settings saved for ${repository.full_name}`);
      refresh();
    } catch (caught) {
      const message =
        caught instanceof ApiError && caught.isProFeatureRequired
          ? "Auto-approve and auto-merge are Pro features. Upgrade to Pro to enable them; auto-fix is available on every plan."
          : caught instanceof ApiError
            ? caught.message
            : "Saving failed. Please try again.";
      setSaveState("error");
      setSaveError(message);
      toast(message, "danger");
    }
  };

  return (
    <>
      <section className="panel table-panel" aria-labelledby="installed">
        <div className="table-panel-head">
          <div className="card-head">
            <div>
              <h2 id="installed">Installed repositories</h2>
              <p className="panel-sub">
                {plan === "paid"
                  ? "Pro covers unlimited active repositories"
                  : "Free plan covers 2 active repositories"}{" "}
                · select a repository to configure it
              </p>
            </div>
            <div className="card-head-actions">
              <a className="btn btn-outline btn-small" href={GITHUB_APP_URL}>
                <GithubIcon size={15} /> Manage on GitHub
              </a>
            </div>
          </div>
        </div>

        <div className="table-toolbar">
          <label className="search-box">
            <SearchIcon size={16} />
            <input
              type="search"
              value={query}
              placeholder="Search repositories…"
              aria-label="Search repositories"
              onChange={(event) => {
                setQuery(event.target.value);
                resetPage();
              }}
            />
            {query ? (
              <button
                type="button"
                className="search-clear"
                aria-label="Clear search"
                onClick={() => {
                  setQuery("");
                  resetPage();
                }}
              >
                <CloseIcon size={13} />
              </button>
            ) : null}
          </label>
          <div className="filter-chips" role="group" aria-label="Filter repositories">
            {FILTERS.map((entry) => (
              <button
                key={entry.key}
                type="button"
                className={`filter-chip${filter === entry.key ? " filter-chip-on" : ""}`}
                aria-pressed={filter === entry.key}
                onClick={() => {
                  setFilter(entry.key);
                  resetPage();
                }}
              >
                {entry.label}
                <span className="mono">{counts[entry.key]}</span>
              </button>
            ))}
          </div>
          <label className="sort-select">
            Sort
            <select
              value={sort}
              aria-label="Sort repositories"
              onChange={(event) => {
                setSort(event.target.value as RepositorySort);
                resetPage();
              }}
            >
              <option value="name">Name A–Z</option>
              <option value="recent">Recent first</option>
            </select>
          </label>
        </div>

        {repos.length === 0 ? (
          <EmptyState
            icon={<FolderIcon size={24} />}
            title="No repositories connected"
            action={
              <a className="btn btn-primary btn-small" href={GITHUB_APP_URL}>
                <GithubIcon size={15} /> Add repositories on GitHub
              </a>
            }
          >
            No repositories are connected to this installation yet. Add
            repositories to the GitHub App installation, then reload this
            page.
          </EmptyState>
        ) : filtered.length === 0 ? (
          <EmptyState
            icon={<SearchIcon size={24} />}
            title="No repositories match"
            action={
              <button
                type="button"
                className="btn btn-outline btn-small"
                onClick={() => {
                  setQuery("");
                  setFilter("all");
                  resetPage();
                }}
              >
                Clear search and filters
              </button>
            }
          >
            {searching
              ? `Nothing matches ${query.trim() ? `“${query.trim()}”` : "this filter"} in the ${filter === "all" ? "" : `${filter} `}repositories of this installation.`
              : "No repositories to show."}
          </EmptyState>
        ) : (
          <>
            <div className="table-scroll">
              <table className="dash-table">
                <thead>
                  <tr>
                    <th scope="col">Repository</th>
                    <th scope="col" className="col-hide-mobile">Visibility</th>
                    <th scope="col" className="col-hide-mobile">Language</th>
                    <th scope="col" className="col-hide-mobile">Reviews</th>
                    <th scope="col">Status</th>
                    <th scope="col" className="col-chev" aria-label="Open settings" />
                  </tr>
                </thead>
                <tbody>
                  {pageData.items.map((r) => (
                    <tr
                      key={r.id}
                      className={`row-clickable${r.id === selectedId ? " row-selected" : ""}`}
                      onClick={() => {
                        setSelectedId(r.id);
                        setSaveState("idle");
                        setSaveError(null);
                      }}
                    >
                      <td>
                        <button
                          type="button"
                          className="repo-open"
                          aria-label={`Open settings for ${r.full_name}`}
                          onClick={() => {
                            setSelectedId(r.id);
                            setSaveState("idle");
                            setSaveError(null);
                          }}
                        >
                        <span className="repo-cell">
                          <span className="repo-icon">
                            {r.is_private ? <LockIcon size={16} /> : <FolderIcon size={16} />}
                          </span>
                          <span className="repo-text">
                            <b>{r.full_name}</b>
                            <small>
                              {r.active
                                ? r.enabled
                                  ? "Reviews on"
                                  : "Reviews off"
                                : plan === "paid"
                                  ? "Activate it in settings"
                                  : "Upgrade to Pro or free a slot to activate"}
                            </small>
                          </span>
                        </span>
                        </button>
                      </td>
                      <td className="cell-muted col-hide-mobile">
                        {r.is_private ? "Private" : "Public"}
                      </td>
                      <td className="cell-muted col-hide-mobile">
                        {r.language === "bn" ? "বাংলা" : "English"}
                      </td>
                      <td className="cell-muted col-hide-mobile">
                        {r.enabled ? "On" : "Off"}
                      </td>
                      <td>
                        <StatusPill tone={r.active ? "ok" : "warn"}>
                          {r.active ? "Active" : "Inactive"}
                        </StatusPill>
                      </td>
                      <td className="row-chev col-chev">
                        <ChevronRightIcon size={16} />
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <div className="pagination">
              <div className="pagination-left">
                <span aria-live="polite">
                  Showing {pageData.from}–{pageData.to} of {pageData.total}
                  {searching ? ` (filtered from ${repos.length})` : ""}
                </span>
                <label className="page-size">
                  Rows
                  <select
                    value={pageSize}
                    aria-label="Repositories per page"
                    onChange={(event) => {
                      setPageSize(Number(event.target.value) as PageSize);
                      resetPage();
                    }}
                  >
                    {PAGE_SIZES.map((size) => (
                      <option key={size} value={size}>
                        {size}
                      </option>
                    ))}
                  </select>
                </label>
              </div>
              <div className="pagination-btns">
                <button
                  type="button"
                  className="page-btn"
                  aria-label="Previous page"
                  disabled={pageData.page <= 1}
                  onClick={() => setPage(pageData.page - 1)}
                >
                  <ChevronLeftIcon size={14} />
                </button>
                {pageNumbers(pageData.page, pageData.pageCount).map(
                  (entry, index) =>
                    entry === "…" ? (
                      <span key={`gap-${index}`} className="page-gap" aria-hidden="true">
                        …
                      </span>
                    ) : (
                      <button
                        key={entry}
                        type="button"
                        className={`page-btn${entry === pageData.page ? " page-btn-on" : ""}`}
                        aria-label={`Page ${entry}`}
                        aria-current={entry === pageData.page ? "page" : undefined}
                        onClick={() => setPage(entry)}
                      >
                        {entry}
                      </button>
                    ),
                )}
                <button
                  type="button"
                  className="page-btn"
                  aria-label="Next page"
                  disabled={pageData.page >= pageData.pageCount}
                  onClick={() => setPage(pageData.page + 1)}
                >
                  <ChevronRightIcon size={14} />
                </button>
              </div>
            </div>
          </>
        )}
      </section>

      {plan === "free" && repos.length > 0 ? (
        <div className="limit-note">
          <b>Free plan limit</b>
          Niuna reviews your {activeCount} active{" "}
          {activeCount === 1 ? "repository" : "repositories"} (2 maximum). On
          other repositories it posts one limit comment per PR instead of
          reviewing. Pro removes the limit.
        </div>
      ) : null}

      {repo && draft ? (
        <RepositoryDrawer
          repo={repo}
          draft={draft}
          plan={plan}
          dirty={dirty}
          saveState={saveState}
          saveError={saveError}
          onUpdate={update}
          onSave={() => void save()}
          onDiscard={() => {
            setDraftState({ repoId: repo.id, draft: toDraft(repo) });
            setSaveState("idle");
            setSaveError(null);
          }}
          onClose={closeDrawer}
        />
      ) : null}
    </>
  );
}

function RepositoryDrawer({
  repo,
  draft,
  plan,
  dirty,
  saveState,
  saveError,
  onUpdate,
  onSave,
  onDiscard,
  onClose,
}: {
  repo: RepositorySettings;
  draft: Draft;
  plan: "free" | "paid";
  dirty: boolean;
  saveState: "idle" | "saving" | "saved" | "error";
  saveError: string | null;
  onUpdate: (patch: Partial<Draft>) => void;
  onSave: () => void;
  onDiscard: () => void;
  onClose: () => void;
}) {
  const closeRef = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    closeRef.current?.focus();
  }, [repo.id]);

  return (
    <div className="overlay overlay-right" role="presentation" onClick={onClose}>
      <aside
        className="drawer"
        role="dialog"
        aria-modal="true"
        aria-labelledby="repo-settings-title"
        onClick={(event) => event.stopPropagation()}
      >
        <div className="drawer-head">
          <div>
            <h2 id="repo-settings-title">
              {repo.full_name}
              {dirty ? <span className="dirty-dot" aria-label="Unsaved changes" /> : null}
            </h2>
            <p className="panel-sub">Repository settings</p>
          </div>
          <button
            ref={closeRef}
            type="button"
            className="icon-btn"
            aria-label="Close repository settings"
            onClick={onClose}
          >
            <CloseIcon size={17} />
          </button>
        </div>
        <div className="drawer-chips">
          <StatusPill tone={repo.active ? "ok" : "warn"}>
            {repo.active ? "Active" : "Inactive"}
          </StatusPill>
          <span className="dash-chip dash-chip-free">
            {repo.is_private ? "Private" : "Public"}
          </span>
          <span className="dash-chip dash-chip-free">
            {draft.language === "bn" ? "বাংলা reviews" : "English reviews"}
          </span>
        </div>

        <div className="field toggle-row">
          <div>
            <span className="field-label">Active repository</span>
            <p>
              {plan === "paid"
                ? "Niuna reviews pull requests here"
                : "Counts toward the 2-repository Free plan limit"}
            </p>
          </div>
          <button
            type="button"
            role="switch"
            aria-checked={draft.active}
            aria-label="Active repository"
            className="toggle"
            onClick={() => onUpdate({ active: !draft.active })}
          />
        </div>

        <div className="field toggle-row">
          <div>
            <span className="field-label">Reviews enabled</span>
            <p>Auto-review new and updated pull requests</p>
          </div>
          <button
            type="button"
            role="switch"
            aria-checked={draft.enabled}
            aria-label="Reviews enabled"
            className="toggle"
            onClick={() => onUpdate({ enabled: !draft.enabled })}
          />
        </div>

        <div className="field">
          <span className="field-label" id="language-label">
            Review language
          </span>
          <div className="segmented" role="group" aria-labelledby="language-label">
            <button
              type="button"
              aria-pressed={draft.language === "en"}
              onClick={() => onUpdate({ language: "en" })}
            >
              English
            </button>
            <button
              type="button"
              aria-pressed={draft.language === "bn"}
              onClick={() => onUpdate({ language: "bn" })}
            >
              বাংলা
            </button>
          </div>
        </div>

        <div className="field">
          <label htmlFor="ignore-paths">Ignore paths</label>
          <p>One glob per line. Lockfiles and generated files are always skipped.</p>
          <textarea
            id="ignore-paths"
            className="mono"
            rows={4}
            placeholder={"dist/**\n*.snap"}
            value={draft.ignorePaths}
            onChange={(e) => onUpdate({ ignorePaths: e.target.value })}
          />
        </div>

        <div className="field">
          <label htmlFor="custom-instructions">Custom instructions</label>
          <p>Added to the review prompt for this repository.</p>
          <textarea
            id="custom-instructions"
            rows={4}
            maxLength={2000}
            value={draft.customInstructions}
            onChange={(e) => onUpdate({ customInstructions: e.target.value })}
          />
          <p className="char-count">{draft.customInstructions.length} / 2000</p>
        </div>

        <AutonomyToggles
          plan={plan}
          settings={{
            auto_fix: draft.auto_fix,
            auto_approve: draft.auto_approve,
            auto_merge: draft.auto_merge,
          }}
          onChange={(key: AutonomyKey, value: boolean) =>
            onUpdate({ [key]: value })
          }
        />

        <div className="drawer-foot">
          <button
            type="button"
            className="btn btn-primary"
            disabled={saveState === "saving" || (!dirty && saveState !== "error")}
            onClick={onSave}
          >
            {saveState === "saving" ? (
              "Saving…"
            ) : saveState === "saved" && !dirty ? (
              <>
                <CheckIcon size={15} /> Saved
              </>
            ) : (
              dirty
                ? "Save settings"
                : "No changes to save"
            )}
          </button>
          {dirty ? (
            <button type="button" className="btn btn-outline" onClick={onDiscard}>
              Discard changes
            </button>
          ) : null}
          {saveState === "error" && saveError ? (
            <p className="form-note form-error" role="alert">
              {saveError}
            </p>
          ) : (
            <p className="form-note">
              Settings apply to the next review. Code is never stored.
            </p>
          )}
        </div>
      </aside>
    </div>
  );
}
