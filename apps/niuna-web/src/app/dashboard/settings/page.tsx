"use client";

import { useState } from "react";

import { dashboardData, GITHUB_APP_URL, type ReviewLanguage } from "@/lib/mock-data";

export default function SettingsPage() {
  const { account } = dashboardData;
  const [language, setLanguage] = useState<ReviewLanguage>("en");
  const [usageEmail, setUsageEmail] = useState(true);

  return (
    <div className="two-col">
      <section className="panel" aria-labelledby="github-account">
        <h2 id="github-account">GitHub account</h2>
        <p className="panel-sub">Signed in with GitHub only</p>
        <div className="account-row">
          <span className="avatar" aria-hidden="true">S</span>
          <div>
            <b>{account.name}</b>
            <small>@{account.login} · {account.email}</small>
          </div>
        </div>
        {/* TODO(step-8b): real GitHub OAuth session sign-out. */}
        <button type="button" className="btn btn-light">Sign out</button>
      </section>

      <section className="panel" aria-labelledby="installations">
        <h2 id="installations">Installations</h2>
        <p className="panel-sub">Where Niuna is installed</p>
        <div className="repo-item" aria-current="true">
          <span className="row">
            <b>Seizmann</b>
            <span className="status">ACTIVE</span>
          </span>
          <p>Personal · Free · 2 active repos</p>
        </div>
        <div className="repo-item">
          <span className="row">
            <b>SpritexAI</b>
            <a className="status" href={GITHUB_APP_URL}>INSTALL</a>
          </span>
          <p>Organization · not installed yet</p>
        </div>
      </section>

      <section className="panel" aria-labelledby="preferences">
        <h2 id="preferences">Preferences</h2>
        <p className="panel-sub">Applies to new repositories</p>
        <div className="field">
          <span className="field-label" id="default-language">Default review language</span>
          <div className="segmented" role="group" aria-labelledby="default-language">
            <button type="button" aria-pressed={language === "en"} onClick={() => setLanguage("en")}>
              English
            </button>
            <button type="button" aria-pressed={language === "bn"} onClick={() => setLanguage("bn")}>
              বাংলা
            </button>
          </div>
        </div>
        <div className="field toggle-row">
          <span className="field-label">Email me when usage reaches 80% of my plan</span>
          <button
            type="button"
            role="switch"
            aria-checked={usageEmail}
            aria-label="Email me when usage reaches 80% of my plan"
            className="toggle"
            onClick={() => setUsageEmail(!usageEmail)}
          />
        </div>
      </section>

      <section className="panel danger" aria-labelledby="danger-zone">
        <h2 id="danger-zone">Danger zone</h2>
        <p className="panel-sub">Uninstall and data deletion</p>
        <p>
          Uninstalling the GitHub App stops all reviews immediately. Niuna stores metadata only —
          no code, diffs or comment text. Installation data is deleted after a 30-day grace
          period, or immediately on request.
        </p>
        <a className="btn btn-danger" href={GITHUB_APP_URL}>Uninstall on GitHub</a>
      </section>
    </div>
  );
}
