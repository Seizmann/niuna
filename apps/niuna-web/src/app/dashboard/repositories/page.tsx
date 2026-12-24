"use client";

import { useState } from "react";

import { dashboardData, GITHUB_APP_URL, type RepositorySettings } from "@/lib/mock-data";

export default function RepositoriesPage() {
  const [repos, setRepos] = useState<RepositorySettings[]>(dashboardData.repositories);
  const [selected, setSelected] = useState(0);
  const [saved, setSaved] = useState(false);
  const repo = repos[selected];

  const update = (patch: Partial<RepositorySettings>) => {
    setSaved(false);
    setRepos((prev) => prev.map((r, i) => (i === selected ? { ...r, ...patch } : r)));
  };

  return (
    <div className="two-col">
      <section className="panel" aria-labelledby="installed">
        <h2 id="installed">Installed repositories</h2>
        <p className="panel-sub">Free plan covers 2 active repositories</p>
        {repos.map((r, i) => (
          <button
            key={r.fullName}
            type="button"
            className="repo-item"
            aria-pressed={i === selected}
            onClick={() => setSelected(i)}
          >
            <span className="row">
              <b>{r.fullName}</b>
              <span className={`status${r.active ? "" : " warn"}`}>
                {r.active ? "ACTIVE" : "INACTIVE — LIMIT"}
              </span>
            </span>
            <p>
              {r.visibility} · {r.active ? (r.language === "bn" ? "বাংলা reviews" : "English reviews") : "not active"}
            </p>
            <span className="mono-note">
              {r.active ? (r.reviewsEnabled ? "Reviews on" : "Reviews off") : "Upgrade to Pro to activate"}
            </span>
          </button>
        ))}
        <div className="limit-note">
          <b>Free plan limit</b>
          Niuna reviews your first 2 active repositories. On other repositories it posts one limit
          comment per PR instead of reviewing. Pro removes the limit.
        </div>
        <a className="btn btn-dark" href={GITHUB_APP_URL}>
          Manage repository access on GitHub
        </a>
      </section>

      <section className="panel" aria-labelledby="repo-settings">
        <h2 id="repo-settings" className="mono" style={{ fontSize: 17 }}>{repo.fullName}</h2>
        <p className="panel-sub">Repository settings</p>

        <div className="field toggle-row">
          <div>
            <span className="field-label">Reviews enabled</span>
            <p>Auto-review new and updated pull requests</p>
          </div>
          <button
            type="button"
            role="switch"
            aria-checked={repo.reviewsEnabled}
            aria-label="Reviews enabled"
            className="toggle"
            onClick={() => update({ reviewsEnabled: !repo.reviewsEnabled })}
          />
        </div>

        <div className="field">
          <span className="field-label" id="language-label">Review language</span>
          <div className="segmented" role="group" aria-labelledby="language-label">
            <button type="button" aria-pressed={repo.language === "en"} onClick={() => update({ language: "en" })}>
              English
            </button>
            <button type="button" aria-pressed={repo.language === "bn"} onClick={() => update({ language: "bn" })}>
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
            value={repo.ignorePaths}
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
            value={repo.customInstructions}
            onChange={(e) => update({ customInstructions: e.target.value })}
          />
          <p className="char-count">{repo.customInstructions.length} / 2000</p>
        </div>

        {/* TODO(step-8b): persist via backend API once GitHub sign-in lands. */}
        <button type="button" className="btn btn-primary save-btn" onClick={() => setSaved(true)}>
          {saved ? "Saved ✓" : "Save settings"}
        </button>
        <p className="form-note">Settings apply to the next review. Code is never stored.</p>
      </section>
    </div>
  );
}
