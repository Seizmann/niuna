"use client";

import { useState } from "react";

import {
  ErrorPanel,
  LoadingPanel,
  NoInstallationPanel,
  SignInPrompt,
  useApiData,
  useDashboard,
} from "@/components/dashboard-provider";
import {
  ApiError,
  fetchRepositories,
  patchRepository,
  type RepositorySettings,
  type ReviewLanguage,
} from "@/lib/api";
import { GITHUB_APP_URL } from "@/lib/site";

interface Draft {
  active: boolean;
  enabled: boolean;
  language: ReviewLanguage;
  ignorePaths: string;
  customInstructions: string;
}

function toDraft(repo: RepositorySettings): Draft {
  return {
    active: repo.active,
    enabled: repo.enabled,
    language: repo.language,
    ignorePaths: repo.ignore_paths.join("\n"),
    customInstructions: repo.custom_instructions ?? "",
  };
}

export default function RepositoriesPage() {
  const { selected, refresh } = useDashboard();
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

  const repos = (data?.repositories ?? []).map((r) => overrides[r.id] ?? r);
  const repo = repos.find((r) => r.id === selectedId) ?? repos[0] ?? null;
  const draft =
    repo && draftState?.repoId === repo.id ? draftState.draft : repo ? toDraft(repo) : null;

  if (loading && !data) {
    return <LoadingPanel label="Loading repositories…" />;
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
  const plan = data.installation.plan;
  const activeCount = repos.filter((r) => r.active).length;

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
      });
      setOverrides((prev) => ({ ...prev, [repository.id]: repository }));
      setDraftState({ repoId: repository.id, draft: toDraft(repository) });
      setSaveState("saved");
      refresh();
    } catch (caught) {
      setSaveState("error");
      setSaveError(
        caught instanceof ApiError
          ? caught.message
          : "Saving failed. Please try again.",
      );
    }
  };

  return (
    <div className="two-col">
      <section className="panel" aria-labelledby="installed">
        <h2 id="installed">Installed repositories</h2>
        <p className="panel-sub">
          {plan === "paid"
            ? "Pro covers unlimited active repositories"
            : "Free plan covers 2 active repositories"}
        </p>
        {repos.length === 0 ? (
          <p className="muted">
            No repositories are connected to this installation yet. Add
            repositories to the GitHub App installation, then reload.
          </p>
        ) : (
          repos.map((r) => (
            <button
              key={r.id}
              type="button"
              className="repo-item"
              aria-pressed={r.id === repo?.id}
              onClick={() => {
                setSelectedId(r.id);
                setSaveState("idle");
                setSaveError(null);
              }}
            >
              <span className="row">
                <b>{r.full_name}</b>
                <span className={`status${r.active ? "" : " warn"}`}>
                  {r.active ? "ACTIVE" : "INACTIVE"}
                </span>
              </span>
              <p>
                {r.is_private ? "Private" : "Public"} ·{" "}
                {r.active
                  ? r.language === "bn"
                    ? "বাংলা reviews"
                    : "English reviews"
                  : "not active"}
              </p>
              <span className="mono-note">
                {r.active
                  ? r.enabled
                    ? "Reviews on"
                    : "Reviews off"
                  : plan === "paid"
                    ? "Activate it in settings"
                    : "Upgrade to Pro or free a slot to activate"}
              </span>
            </button>
          ))
        )}
        {plan === "free" ? (
          <div className="limit-note">
            <b>Free plan limit</b>
            Niuna reviews your {activeCount} active{" "}
            {activeCount === 1 ? "repository" : "repositories"} (2 maximum). On
            other repositories it posts one limit comment per PR instead of
            reviewing. Pro removes the limit.
          </div>
        ) : null}
        <a className="btn btn-dark" href={GITHUB_APP_URL}>
          Manage repository access on GitHub
        </a>
      </section>

      {repo && draft ? (
        <section className="panel" aria-labelledby="repo-settings">
          <h2 id="repo-settings" className="mono" style={{ fontSize: 17 }}>
            {repo.full_name}
          </h2>
          <p className="panel-sub">Repository settings</p>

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
              onClick={() => update({ active: !draft.active })}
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
              onClick={() => update({ enabled: !draft.enabled })}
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
                onClick={() => update({ language: "en" })}
              >
                English
              </button>
              <button
                type="button"
                aria-pressed={draft.language === "bn"}
                onClick={() => update({ language: "bn" })}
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
              value={draft.ignorePaths}
              onChange={(e) => update({ ignorePaths: e.target.value })}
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
              onChange={(e) => update({ customInstructions: e.target.value })}
            />
            <p className="char-count">{draft.customInstructions.length} / 2000</p>
          </div>

          <button
            type="button"
            className="btn btn-primary save-btn"
            disabled={saveState === "saving"}
            onClick={() => void save()}
          >
            {saveState === "saving"
              ? "Saving…"
              : saveState === "saved"
                ? "Saved ✓"
                : "Save settings"}
          </button>
          {saveState === "error" && saveError ? (
            <p className="form-note form-error" role="alert">
              {saveError}
            </p>
          ) : (
            <p className="form-note">
              Settings apply to the next review. Code is never stored.
            </p>
          )}
        </section>
      ) : (
        <section className="panel" aria-labelledby="repo-settings">
          <h2 id="repo-settings">Repository settings</h2>
          <p className="panel-sub">
            Connect a repository to this installation to configure it here.
          </p>
        </section>
      )}
    </div>
  );
}
