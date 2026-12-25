"use client";

import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useState,
  type ReactNode,
} from "react";

import { AlertIcon, GithubIcon, PlusIcon } from "@/components/icons";
import { EmptyState, SkeletonCards } from "@/components/dashboard-ui";
import {
  ApiError,
  fetchOverview,
  fetchSettings,
  signInUrl,
  type DashboardUser,
  type Installation,
  type OverviewResponse,
} from "@/lib/api";
import { GITHUB_APP_URL } from "@/lib/site";

const SELECTED_KEY = "niuna.installation_id";

interface DashboardContextValue {
  user: DashboardUser | null;
  overview: OverviewResponse | null;
  installations: Installation[];
  selected: Installation | null;
  loading: boolean;
  error: ApiError | null;
  authError: string | null;
  selectInstallation: (id: string) => void;
  refresh: () => void;
}

const DashboardContext = createContext<DashboardContextValue | null>(null);

export function useDashboard(): DashboardContextValue {
  const value = useContext(DashboardContext);
  if (!value) {
    throw new Error("useDashboard must be used inside DashboardProvider");
  }
  return value;
}

const AUTH_ERROR_MESSAGES: Record<string, string> = {
  access_denied: "GitHub sign-in was cancelled. Try again when you are ready.",
  invalid_state:
    "That sign-in link expired or was already used. Please sign in again.",
  missing_code: "GitHub did not finish the sign-in. Please try again.",
  github_sign_in_failed:
    "GitHub sign-in failed on our side. Please try again in a moment.",
  account_not_active:
    "This account is not active. Contact support if you think this is a mistake.",
};

/**
 * Loads the signed-in user and overview once for the dashboard
 * shell, tracks the selected installation (persisted locally), and
 * exposes loading / 401 / error state to the layout and pages.
 */
export function DashboardProvider({ children }: { children: ReactNode }) {
  // request.id undefined means "not chosen yet": the first fetch
  // reads the remembered installation from localStorage. Bumping
  // nonce refetches (refresh / installation switch).
  const [request, setRequest] = useState<{
    id: string | null | undefined;
    nonce: number;
  }>({ id: undefined, nonce: 0 });
  const key = `${request.id ?? "stored"}:${request.nonce}`;
  const [result, setResult] = useState<{
    key: string;
    user: DashboardUser | null;
    overview: OverviewResponse | null;
    error: ApiError | null;
  } | null>(null);
  const [authError] = useState<string | null>(() => {
    if (typeof window === "undefined") return null;
    const code = new URLSearchParams(window.location.search).get("auth_error");
    return code
      ? (AUTH_ERROR_MESSAGES[code] ??
          "GitHub sign-in failed. Please try again.")
      : null;
  });

  useEffect(() => {
    let cancelled = false;
    const wantedId =
      request.id === undefined
        ? window.localStorage.getItem(SELECTED_KEY)
        : request.id;
    const run = async (
      id: string | null,
      allowFallback: boolean,
    ): Promise<void> => {
      try {
        const [overview, settings] = await Promise.all([
          fetchOverview(id),
          fetchSettings(),
        ]);
        if (cancelled) return;
        const selectedId = overview.installation?.id ?? null;
        if (selectedId) {
          window.localStorage.setItem(SELECTED_KEY, selectedId);
        }
        setResult({ key, user: settings.user, overview, error: null });
      } catch (caught) {
        // A remembered installation from another account (or one
        // that was uninstalled) 404s; fall back to the default
        // instead of trapping the user on an error panel.
        if (
          allowFallback &&
          id &&
          caught instanceof ApiError &&
          caught.code === "installation_not_found"
        ) {
          window.localStorage.removeItem(SELECTED_KEY);
          await run(null, false);
          return;
        }
        if (!cancelled) {
          setResult({
            key,
            user: null,
            overview: null,
            error:
              caught instanceof ApiError
                ? caught
                : new ApiError(0, "network_error", "Something went wrong."),
          });
        }
      }
    };
    void run(wantedId, true);
    return () => {
      cancelled = true;
    };
  }, [request, key]);

  const selectInstallation = useCallback((id: string) => {
    setRequest((prev) => ({ id, nonce: prev.nonce + 1 }));
  }, []);

  const refresh = useCallback(() => {
    setRequest((prev) => ({ id: prev.id, nonce: prev.nonce + 1 }));
  }, []);

  // Installing the GitHub App happens in another tab; when the
  // user comes back to a dashboard that still shows no
  // installation, refetch instead of leaving the stale
  // "Install Niuna on GitHub" panel up until a manual reload.
  const hasInstallation = Boolean(result?.overview?.installation);
  useEffect(() => {
    if (hasInstallation) return;
    const onFocus = () => {
      if (document.visibilityState === "visible") {
        setRequest((prev) => ({ id: prev.id, nonce: prev.nonce + 1 }));
      }
    };
    window.addEventListener("focus", onFocus);
    document.addEventListener("visibilitychange", onFocus);
    return () => {
      window.removeEventListener("focus", onFocus);
      document.removeEventListener("visibilitychange", onFocus);
    };
  }, [hasInstallation]);

  const overview = result?.overview ?? null;
  const value: DashboardContextValue = {
    user: result?.user ?? null,
    overview,
    installations: overview?.installations ?? [],
    selected: overview?.installation ?? null,
    loading: result?.key !== key,
    error: result?.key === key ? result.error : null,
    authError,
    selectInstallation,
    refresh,
  };

  return (
    <DashboardContext.Provider value={value}>{children}</DashboardContext.Provider>
  );
}

/** Sign-in prompt shown on 401 (and after a failed OAuth callback). */
export function SignInPrompt({ returnTo }: { returnTo: string }) {
  const { authError } = useDashboard();
  return (
    <section className="panel state-panel" aria-labelledby="sign-in-title">
      <EmptyState
        icon={<GithubIcon size={24} />}
        title="Sign in to your dashboard"
        action={
          <a className="btn btn-primary" href={signInUrl(returnTo)}>
            <GithubIcon size={16} /> Sign in with GitHub
          </a>
        }
      >
        Niuna accounts are GitHub accounts — there is no separate password.
        We read your GitHub installations to show your dashboard; your code
        is never stored.
      </EmptyState>
      {authError ? (
        <p className="notice notice-warn" role="alert">
          <AlertIcon size={16} />
          <span>
            <b>Sign-in did not finish.</b> {authError}
          </span>
        </p>
      ) : null}
      <span id="sign-in-title" className="sr-only">
        Sign in to your dashboard
      </span>
    </section>
  );
}

export function LoadingPanel({ label = "Loading your dashboard…" }: { label?: string }) {
  return <SkeletonCards label={label} />;
}

export function ErrorPanel({
  error,
  onRetry,
}: {
  error: ApiError;
  onRetry: () => void;
}) {
  return (
    <section className="panel state-panel" role="alert">
      <EmptyState
        warn
        icon={<AlertIcon size={24} />}
        title="Something went wrong"
        action={
          <button type="button" className="btn btn-dark" onClick={onRetry}>
            Try again
          </button>
        }
      >
        {error.message}
      </EmptyState>
    </section>
  );
}

/** Empty state for a signed-in user with no installation yet. */
export function NoInstallationPanel() {
  return (
    <section className="panel state-panel" aria-labelledby="install-title">
      <EmptyState
        icon={<PlusIcon size={24} />}
        title="Install Niuna on GitHub"
        action={
          <a className="btn btn-primary" href={GITHUB_APP_URL}>
            <GithubIcon size={16} /> Install RexiO Niuna
          </a>
        }
      >
        Your account has no Niuna installation yet. Install the GitHub App
        on your account or organization, then sign in again so the
        dashboard can pick it up. Free plan: 2 repositories, 50 reviews a
        month. Code is never stored.
      </EmptyState>
      <span id="install-title" className="sr-only">
        Install Niuna on GitHub
      </span>
    </section>
  );
}

/**
 * Small data hook for dashboard pages: runs the loader when the
 * selected installation changes and exposes loading/error state.
 */
export function useApiData<T>(
  loader: (installationId: string | null) => Promise<T>,
  installationId: string | null,
): { data: T | null; loading: boolean; error: ApiError | null; reload: () => void } {
  const [nonce, setNonce] = useState(0);
  const key = `${installationId ?? ""}:${nonce}`;
  const [result, setResult] = useState<{
    key: string;
    data: T | null;
    error: ApiError | null;
  } | null>(null);

  useEffect(() => {
    let cancelled = false;
    loader(installationId)
      .then((data) => {
        if (!cancelled) setResult({ key, data, error: null });
      })
      .catch((caught: unknown) => {
        if (!cancelled) {
          setResult({
            key,
            data: null,
            error:
              caught instanceof ApiError
                ? caught
                : new ApiError(0, "network_error", "Something went wrong."),
          });
        }
      });
    return () => {
      cancelled = true;
    };
  }, [loader, installationId, key]);

  const reload = useCallback(() => setNonce((n) => n + 1), []);
  const current = result?.key === key ? result : null;
  return {
    data: current?.data ?? null,
    loading: current === null,
    error: current?.error ?? null,
    reload,
  };
}
