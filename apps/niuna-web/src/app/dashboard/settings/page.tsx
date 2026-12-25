"use client";

import { useRouter } from "next/navigation";
import { useState } from "react";

import {
  ErrorPanel,
  SignInPrompt,
  useApiData,
  useDashboard,
} from "@/components/dashboard-provider";
import {
  ConfirmDialog,
  EmptyState,
  SkeletonCards,
  StatusPill,
  useToast,
} from "@/components/dashboard-ui";
import { Avatar } from "@/components/avatar";
import { CheckIcon, GithubIcon, PlusIcon } from "@/components/icons";
import { ApiError, fetchSettings, logout, planLabel } from "@/lib/api";
import { GITHUB_APP_URL } from "@/lib/site";

export default function SettingsPage() {
  const router = useRouter();
  const toast = useToast();
  const { selected, selectInstallation } = useDashboard();
  const { data, loading, error, reload } = useApiData(fetchSettings, null);
  const [signingOut, setSigningOut] = useState(false);
  const [signOutError, setSignOutError] = useState<string | null>(null);
  const [confirm, setConfirm] = useState<"sign-out" | "uninstall" | null>(null);

  if (loading && !data) {
    return <SkeletonCards label="Loading settings" />;
  }
  if (error?.isUnauthorized) {
    return <SignInPrompt returnTo="/dashboard/settings" />;
  }
  if (error) {
    return <ErrorPanel error={error} onRetry={reload} />;
  }
  if (!data) {
    return <SkeletonCards label="Loading settings" />;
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
      setConfirm(null);
      const message =
        caught instanceof ApiError
          ? caught.message
          : "Sign-out failed. Please try again.";
      setSignOutError(message);
      toast(message, "danger");
    }
  };

  return (
    <>
      <div className="two-col">
        <section className="panel" aria-labelledby="github-account">
          <div className="card-head">
            <div>
              <h2 id="github-account">GitHub account</h2>
              <p className="panel-sub">Signed in with GitHub only</p>
            </div>
            <span className="dash-chip dash-chip-free">GitHub sign-in</span>
          </div>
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
          <dl className="detail-list">
            <div>
              <dt>Installations</dt>
              <dd>{installations.length}</dd>
            </div>
            <div>
              <dt>Code stored</dt>
              <dd>None — metadata only</dd>
            </div>
          </dl>
          <button
            type="button"
            className="btn btn-light"
            style={{ marginTop: 18 }}
            disabled={signingOut}
            onClick={() => setConfirm("sign-out")}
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
          <div className="card-head">
            <div>
              <h2 id="installations">Installations</h2>
              <p className="panel-sub">Where Niuna is installed</p>
            </div>
            {installations.length > 0 ? (
              <span className="dash-chip dash-chip-free">
                {installations.length} total
              </span>
            ) : null}
          </div>
          {installations.length === 0 ? (
            <EmptyState
              icon={<PlusIcon size={24} />}
              title="No installation yet"
              action={
                <a className="btn btn-primary btn-small" href={GITHUB_APP_URL}>
                  <GithubIcon size={15} /> Install RexiO Niuna
                </a>
              }
            >
              Install Niuna on your account or organization to get started.
            </EmptyState>
          ) : (
            installations.map((installation) => {
              const current = installation.id === selected?.id;
              return (
                <button
                  key={installation.id}
                  type="button"
                  className={`install-row${current ? " install-row-current" : ""}`}
                  aria-current={current ? "true" : undefined}
                  onClick={() => {
                    if (!current) {
                      selectInstallation(installation.id);
                      toast(`Switched to ${installation.account_login}`);
                    }
                  }}
                >
                  <Avatar login={installation.account_login} size={34} />
                  <span className="install-row-text">
                    <b>{installation.account_login}</b>
                    <small>
                      {installation.account_type === "organization"
                        ? "Organization"
                        : "Personal"}{" "}
                      · {installation.active_repositories} active{" "}
                      {installation.active_repositories === 1 ? "repo" : "repos"}
                    </small>
                  </span>
                  <span
                    className={`dash-chip ${installation.plan === "paid" ? "dash-chip-pro" : "dash-chip-free"}`}
                  >
                    {planLabel(installation.plan)}
                  </span>
                  {current ? (
                    <span className="dash-pill dash-pill-ok">
                      <CheckIcon size={12} /> Current
                    </span>
                  ) : (
                    <StatusPill tone={installation.status === "active" ? "ok" : "muted"}>
                      {installation.status}
                    </StatusPill>
                  )}
                </button>
              );
            })
          )}
          <a
            className="btn btn-dark btn-block"
            style={{ marginTop: 18 }}
            href={GITHUB_APP_URL}
          >
            <GithubIcon size={16} /> Add another installation on GitHub
          </a>
        </section>
      </div>

      <section className="panel danger" aria-labelledby="danger-zone">
        <h2 id="danger-zone">Danger zone</h2>
        <p className="panel-sub">Uninstall and data deletion</p>
        <p>
          Uninstalling the GitHub App stops all reviews immediately. Niuna
          stores metadata only — no code, diffs or comment text. Installation
          data is deleted after a 30-day grace period, or immediately on
          request.
        </p>
        <button
          type="button"
          className="btn btn-danger"
          onClick={() => setConfirm("uninstall")}
        >
          Uninstall on GitHub
        </button>
      </section>

      <ConfirmDialog
        open={confirm === "sign-out"}
        title="Sign out of Niuna?"
        body="You will need to sign in with GitHub again to open the dashboard. Reviews keep running — signing out only ends this browser session."
        confirmLabel={signingOut ? "Signing out…" : "Sign out"}
        busy={signingOut}
        onCancel={() => setConfirm(null)}
        onConfirm={() => void signOut()}
      />
      <ConfirmDialog
        open={confirm === "uninstall"}
        danger
        title="Uninstall RexiO Niuna?"
        body="This opens GitHub, where uninstalling stops all reviews immediately for that installation. Installation metadata is deleted after a 30-day grace period, or immediately on request."
        confirmLabel="Continue to GitHub"
        onCancel={() => setConfirm(null)}
        onConfirm={() => {
          setConfirm(null);
          window.location.assign(GITHUB_APP_URL);
        }}
      />
    </>
  );
}
