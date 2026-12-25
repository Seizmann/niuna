"use client";

import { useRouter } from "next/navigation";
import { useState } from "react";

import {
  ErrorPanel,
  LoadingPanel,
  SignInPrompt,
  useApiData,
  useDashboard,
} from "@/components/dashboard-provider";
import { Avatar } from "@/components/avatar";
import { ApiError, fetchSettings, logout, planLabel } from "@/lib/api";
import { GITHUB_APP_URL } from "@/lib/site";

export default function SettingsPage() {
  const router = useRouter();
  const { selected, selectInstallation } = useDashboard();
  const { data, loading, error, reload } = useApiData(fetchSettings, null);
  const [signingOut, setSigningOut] = useState(false);
  const [signOutError, setSignOutError] = useState<string | null>(null);

  if (loading && !data) {
    return <LoadingPanel label="Loading settings…" />;
  }
  if (error?.isUnauthorized) {
    return <SignInPrompt returnTo="/dashboard/settings" />;
  }
  if (error) {
    return <ErrorPanel error={error} onRetry={reload} />;
  }
  if (!data) {
    return <LoadingPanel label="Loading settings…" />;
  }
  const { user, installations } = data;

  const signOut = async () => {
    setSigningOut(true);
    setSignOutError(null);
    try {
      await logout();
      router.push("/");
      router.refresh();
    } catch (caught) {
      setSigningOut(false);
      setSignOutError(
        caught instanceof ApiError
          ? caught.message
          : "Sign-out failed. Please try again.",
      );
    }
  };

  return (
    <div className="two-col">
      <section className="panel" aria-labelledby="github-account">
        <h2 id="github-account">GitHub account</h2>
        <p className="panel-sub">Signed in with GitHub only</p>
        <div className="account-row">
          <Avatar login={user.login} avatarUrl={user.avatar_url} size={56} />
          <div>
            <b>{user.display_name ?? user.login}</b>
            <small>
              @{user.login}
              {user.email ? ` · ${user.email}` : ""}
            </small>
          </div>
        </div>
        <button
          type="button"
          className="btn btn-light"
          disabled={signingOut}
          onClick={() => void signOut()}
        >
          {signingOut ? "Signing out…" : "Sign out"}
        </button>
        {signOutError ? (
          <p className="form-note form-error" role="alert">
            {signOutError}
          </p>
        ) : null}
      </section>

      <section className="panel" aria-labelledby="installations">
        <h2 id="installations">Installations</h2>
        <p className="panel-sub">Where Niuna is installed</p>
        {installations.length === 0 ? (
          <div className="repo-item">
            <span className="row">
              <b>No installation yet</b>
              <a className="status" href={GITHUB_APP_URL}>Install</a>
            </span>
            <p>Install Niuna on your account or organization to get started</p>
          </div>
        ) : (
          installations.map((installation) => (
            <button
              key={installation.id}
              type="button"
              className="repo-item"
              aria-current={installation.id === selected?.id ? "true" : undefined}
              onClick={() => selectInstallation(installation.id)}
            >
              <span className="row">
                <b>{installation.account_login}</b>
                <span className="status">{installation.status}</span>
              </span>
              <p>
                {installation.account_type === "organization"
                  ? "Organization"
                  : "Personal"}{" "}
                · {planLabel(installation.plan)} ·{" "}
                {installation.active_repositories} active{" "}
                {installation.active_repositories === 1 ? "repo" : "repos"}
              </p>
            </button>
          ))
        )}
        <a className="btn btn-dark" href={GITHUB_APP_URL}>
          Add another installation on GitHub
        </a>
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
