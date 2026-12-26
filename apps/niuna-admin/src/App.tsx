import { useCallback, useEffect, useRef, useState } from "react";

import {
  Avatar,
  CopyButton,
  DigitBoxes,
  Icon,
  LogoMark,
  Wordmark,
  ToastProvider,
  useToast,
} from "./components/ui";
import {
  ApiError,
  asRecord,
  fetchAdminMe,
  fetchAdminOverview,
  fetchMe,
  formatCount,
  logout,
  num,
  pick,
  signInUrl,
  totpEnroll,
  totpVerify,
  type Json,
  type MeUser,
  type TotpEnrollResponse,
} from "./lib/api";
import { routeFromHash, type Route } from "./lib/route";
import { InvitesPage } from "./pages/invites";
import { InstallationsPage, OverviewPage, UsersPage } from "./pages/operations";
import { BillingPage, ModelsPage, SettingsPage } from "./pages/system";

type Gate =
  | { kind: "loading" }
  | { kind: "login" }
  | { kind: "denied"; user: MeUser }
  | { kind: "totp"; user: MeUser; enrollFirst: boolean }
  | {
      kind: "ready";
      user: MeUser;
      overview: Json | null;
      /** From /admin/me; false = enrollment prompt, not a block. */
      totpEnabled: boolean | undefined;
    };

const NAV: Array<{
  section: string;
  items: Array<{
    route: Route;
    label: string;
    icon: "overview" | "installations" | "users" | "invites" | "models" | "billing" | "settings";
    countKey?: string;
  }>;
}> = [
  {
    section: "Operations",
    items: [
      { route: "overview", label: "Overview", icon: "overview" },
      { route: "installations", label: "Installations", icon: "installations", countKey: "installations" },
      { route: "users", label: "Users", icon: "users", countKey: "users" },
      { route: "invites", label: "Invites", icon: "invites" },
    ],
  },
  {
    section: "System",
    items: [
      { route: "models", label: "LLM Models", icon: "models" },
      { route: "billing", label: "Billing", icon: "billing" },
      { route: "settings", label: "Settings", icon: "settings" },
    ],
  },
];

const TITLES: Record<Route, string> = {
  overview: "Overview",
  installations: "Installations",
  users: "Users",
  invites: "Invites",
  models: "LLM Models",
  billing: "Billing",
  settings: "Settings",
};

export default function App() {
  return (
    <ToastProvider>
      <Console />
    </ToastProvider>
  );
}

function Console() {
  const [gate, setGate] = useState<Gate>({ kind: "loading" });
  const [route, setRoute] = useState<Route>(() => routeFromHash(window.location.hash));
  const [collapsed, setCollapsed] = useState(
    () => window.localStorage.getItem("niuna-console-sidebar") === "collapsed",
  );
  const [searchSeed, setSearchSeed] = useState("");
  const [globalSearch, setGlobalSearch] = useState("");
  const searchRef = useRef<HTMLInputElement>(null);
  const toast = useToast();

  const navigate = useCallback((next: Route) => {
    window.location.hash = `/${next}`;
    setRoute(next);
  }, []);

  useEffect(() => {
    const onHash = () => setRoute(routeFromHash(window.location.hash));
    window.addEventListener("hashchange", onHash);
    return () => window.removeEventListener("hashchange", onHash);
  }, []);

  useEffect(() => {
    window.localStorage.setItem(
      "niuna-console-sidebar",
      collapsed ? "collapsed" : "expanded",
    );
  }, [collapsed]);

  // Session probe: /me decides login vs signed-in, /admin/me is
  // the authoritative admin + TOTP state, then the overview probe
  // decides the TOTP elevation gate. Before enrollment the backend
  // lets the admin API through (bootstrap), so totp_enabled=false
  // is an enrollment prompt, never a block. The overview response
  // also seeds the Overview screen and sidebar counts.
  const probe = useCallback(async () => {
    let user: MeUser;
    try {
      const me = await fetchMe();
      user = me.user ?? {};
    } catch {
      // Unauthenticated, or the API is unreachable / not configured
      // yet: show the login screen either way.
      setGate({ kind: "login" });
      return;
    }
    if (user.is_admin === false) {
      setGate({ kind: "denied", user });
      return;
    }
    let totpEnabled: boolean | undefined;
    try {
      const adminMe = await fetchAdminMe();
      user = { ...user, ...adminMe.user };
      totpEnabled = adminMe.totp_enabled;
    } catch (err) {
      if (err instanceof ApiError && err.status === 403) {
        setGate({ kind: "denied", user });
        return;
      }
      if (err instanceof ApiError && err.isUnauthorized) {
        setGate({ kind: "login" });
        return;
      }
      // Transient failure: fall through to the overview probe.
    }
    try {
      const overview = await fetchAdminOverview();
      setGate({ kind: "ready", user, overview, totpEnabled });
    } catch (err) {
      if (err instanceof ApiError && err.isTotpRequired) {
        setGate({ kind: "totp", user, enrollFirst: false });
      } else if (err instanceof ApiError && err.status === 403) {
        setGate({ kind: "denied", user });
      } else if (err instanceof ApiError && err.isUnauthorized) {
        setGate({ kind: "login" });
      } else {
        // Transient failure: enter the console; each screen shows
        // its own error state with retry.
        setGate({ kind: "ready", user, overview: null, totpEnabled });
      }
    }
  }, []);

  useEffect(() => {
    void probe();
  }, [probe]);

  // Keyboard: Cmd/Ctrl+K focuses search; G then O/I/U/M/B/S navigates.
  useEffect(() => {
    let awaiting = false;
    let timer = 0;
    const onKey = (event: KeyboardEvent) => {
      const target = event.target as HTMLElement | null;
      const typing =
        target?.tagName === "INPUT" ||
        target?.tagName === "TEXTAREA" ||
        target?.tagName === "SELECT";
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
        event.preventDefault();
        searchRef.current?.focus();
        return;
      }
      if (typing || event.metaKey || event.ctrlKey || event.altKey) return;
      const key = event.key.toLowerCase();
      if (awaiting) {
        awaiting = false;
        const map: Record<string, Route> = {
          o: "overview",
          i: "installations",
          u: "users",
          n: "invites",
          m: "models",
          b: "billing",
          s: "settings",
        };
        const next = map[key];
        if (next) navigate(next);
        return;
      }
      if (key === "g") {
        awaiting = true;
        window.clearTimeout(timer);
        timer = window.setTimeout(() => {
          awaiting = false;
        }, 900);
      }
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [navigate]);

  const signOut = useCallback(() => {
    logout()
      .catch(() => undefined)
      .finally(() => setGate({ kind: "login" }));
  }, []);

  if (gate.kind === "loading") {
    return (
      <div className="gate-screen">
        <div className="gate-loading">
          <LogoMark size={44} />
          <p>Opening Niuna Console…</p>
        </div>
      </div>
    );
  }
  if (gate.kind === "login") return <LoginScreen />;
  if (gate.kind === "denied") {
    return <DeniedScreen user={gate.user} onSignOut={signOut} />;
  }
  if (gate.kind === "totp") {
    return (
      <TotpGate
        user={gate.user}
        enrollFirst={gate.enrollFirst}
        onVerified={() => {
          setGate({ kind: "loading" });
          void probe();
        }}
        onSignOut={signOut}
      />
    );
  }

  const { user, overview, totpEnabled } = gate;
  const counts: Record<string, number | undefined> = overview
    ? {
        installations: num(asRecord(pick(overview, "installations")), "total"),
        users: num(asRecord(pick(overview, "users")), "total"),
      }
    : {};
  const totpEnrolled = totpEnabled;
  const ownerName = user.display_name || user.login || "Owner";

  return (
    <div className={collapsed ? "shell shell-collapsed" : "shell"}>
      <aside className="sidebar">
        <div className="sidebar-brand">
          <LogoMark size={30} />
          {!collapsed && (
            <div className="brand-text">
              <b><Wordmark /></b>
              <span>Console</span>
            </div>
          )}
          <button
            type="button"
            className="icon-btn sidebar-toggle"
            aria-label={collapsed ? "Expand sidebar" : "Collapse sidebar"}
            onClick={() => setCollapsed(!collapsed)}
          >
            <Icon name={collapsed ? "chevronRight" : "chevronLeft"} size={16} />
          </button>
        </div>

        <nav className="sidebar-nav" aria-label="Niuna Console">
          {NAV.map((group) => (
            <div key={group.section} className="nav-group">
              {!collapsed && <div className="nav-section">{group.section}</div>}
              {group.items.map((item) => {
                const count = item.countKey ? counts[item.countKey] : undefined;
                return (
                  <button
                    key={item.route}
                    type="button"
                    className={route === item.route ? "nav-item nav-item-on" : "nav-item"}
                    aria-current={route === item.route ? "page" : undefined}
                    title={collapsed ? item.label : undefined}
                    onClick={() => navigate(item.route)}
                  >
                    <Icon name={item.icon} size={19} />
                    {!collapsed && <span className="nav-label">{item.label}</span>}
                    {!collapsed && count !== undefined && (
                      <span className="nav-count mono">{formatCount(count)}</span>
                    )}
                  </button>
                );
              })}
            </div>
          ))}
        </nav>

        <div className="owner-card">
          <Avatar name={ownerName} src={user.avatar_url} size={34} />
          {!collapsed && (
            <div className="owner-text">
              <b>{ownerName}</b>
              <span>
                <span className="owner-dot" /> Owner · TOTP{" "}
                {totpEnrolled === undefined
                  ? "—"
                  : totpEnrolled
                    ? "on"
                    : "off"}
              </span>
            </div>
          )}
          {!collapsed && (
            <button
              type="button"
              className="icon-btn"
              aria-label="Sign out"
              title="Sign out"
              onClick={signOut}
            >
              <Icon name="chevronDown" size={16} />
            </button>
          )}
        </div>
      </aside>

      <div className="main-column">
        <header className="topbar">
          <div className="crumb">
            <span className="crumb-root">Niuna Console</span>
            <span className="crumb-sep">/</span>
            <b>{TITLES[route]}</b>
          </div>
          <form
            className="topbar-search"
            onSubmit={(event) => {
              event.preventDefault();
              setSearchSeed(globalSearch.trim());
              navigate("installations");
            }}
          >
            <Icon name="search" size={16} />
            <input
              ref={searchRef}
              value={globalSearch}
              onChange={(event) => setGlobalSearch(event.target.value)}
              placeholder="Search installations, users, orders…"
              aria-label="Search installations"
            />
            <kbd>⌘K</kbd>
          </form>
          <span className="pill pill-ok topbar-env">
            <span className="pill-dot" /> Production
          </span>
          <button
            type="button"
            className="topbar-user"
            onClick={() => navigate("settings")}
            aria-label="Owner settings"
          >
            <Avatar name={ownerName} src={user.avatar_url} size={30} />
          </button>
        </header>

        <main className="content">
          {totpEnrolled === false && route !== "settings" && (
            <div className="notice-banner" role="alert">
              <span>
                <b>Authenticator not enrolled.</b> The console currently
                opens with GitHub sign-in alone — enroll TOTP to require
                a second factor.
              </span>
              <button
                type="button"
                className="btn btn-primary btn-small"
                onClick={() => navigate("settings")}
              >
                Enroll in Settings
              </button>
            </div>
          )}
          {route === "overview" && (
            <OverviewPage initial={overview} navigate={navigate} />
          )}
          {route === "installations" && (
            <InstallationsPage key={searchSeed} initialSearch={searchSeed} />
          )}
          {route === "users" && <UsersPage />}
          {route === "invites" && <InvitesPage />}
          {route === "models" && <ModelsPage />}
          {route === "billing" && <BillingPage />}
          {route === "settings" && (
            <SettingsPage
              user={user}
              totpEnrolled={totpEnrolled}
              onSignOut={signOut}
              onReEnroll={() => {
                setGate({ kind: "totp", user, enrollFirst: true });
                if (totpEnrolled) {
                  toast("Re-enrolling replaces your current authenticator secret");
                }
              }}
            />
          )}
        </main>
      </div>

      <nav className="mobile-nav" aria-label="Niuna Console">
        {(
          [
            ["overview", "Overview", "overview"],
            ["installations", "Installs", "installations"],
            ["users", "Users", "users"],
            ["invites", "Invites", "invites"],
            ["models", "Models", "models"],
            ["billing", "Billing", "billing"],
          ] as const
        ).map(([target, label, icon]) => (
          <button
            key={target}
            type="button"
            className={route === target ? "mobile-nav-item mobile-nav-on" : "mobile-nav-item"}
            aria-current={route === target ? "page" : undefined}
            onClick={() => navigate(target)}
          >
            <Icon name={icon} size={21} />
            <span>{label}</span>
          </button>
        ))}
      </nav>
    </div>
  );
}

// ---------------------------------------------------------------------
// Login / denied / TOTP screens
// ---------------------------------------------------------------------

function GateCard({ children }: { children: React.ReactNode }) {
  return (
    <div className="gate-screen">
      <div className="gate-card">
        <div className="gate-brand">
          <LogoMark size={34} />
          <b><Wordmark /></b>
        </div>
        <span className="chip chip-owner-only">Owner only</span>
        {children}
      </div>
      <div className="gate-foot mono">SpritexAI</div>
    </div>
  );
}

function LoginScreen() {
  const authError = new URLSearchParams(window.location.search).get("auth_error");
  return (
    <GateCard>
      <h1>Sign in to Niuna Console</h1>
      <p className="gate-sub">Restricted to the SpritexAI owner account.</p>
      {authError && (
        <p className="form-error" role="alert">
          GitHub sign-in did not complete ({authError.replace(/_/g, " ")}).
          Try again.
        </p>
      )}
      <a className="btn btn-dark btn-block" href={signInUrl()}>
        <Icon name="github" size={18} /> Continue with GitHub
      </a>
      <div className="gate-divider">
        <span className="mono">Then TOTP</span>
      </div>
      <p className="gate-note">
        Once an authenticator is enrolled, GitHub sign-in is followed by
        its 6-digit code. Every owner action is audit-logged.
      </p>
      <p className="gate-note gate-note-muted">
        Lost your authenticator? Recovery codes are in your password manager.
      </p>
    </GateCard>
  );
}

function DeniedScreen({
  user,
  onSignOut,
}: {
  user: MeUser;
  onSignOut: () => void;
}) {
  return (
    <GateCard>
      <h1>Access denied</h1>
      <p className="gate-sub">
        @{user.login ?? "This account"} is signed in, but Niuna Console is
        restricted to the SpritexAI owner account.
      </p>
      <button type="button" className="btn btn-dark btn-block" onClick={onSignOut}>
        Sign out and use another account
      </button>
    </GateCard>
  );
}

function TotpGate({
  user,
  enrollFirst,
  onVerified,
  onSignOut,
}: {
  user: MeUser;
  enrollFirst: boolean;
  onVerified: () => void;
  onSignOut: () => void;
}) {
  const [enrollment, setEnrollment] = useState<TotpEnrollResponse | null>(null);
  const [enrolling, setEnrolling] = useState(false);
  const [code, setCode] = useState("");
  const [recoveryMode, setRecoveryMode] = useState(false);
  const [recoveryCode, setRecoveryCode] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [recoveryCodes, setRecoveryCodes] = useState<string[] | null>(null);
  const toast = useToast();

  const startEnroll = useCallback(() => {
    setEnrolling(true);
    setError(null);
    totpEnroll()
      .then((result) => setEnrollment(result))
      .catch((err: unknown) =>
        setError(
          err instanceof ApiError ? err.message : "Could not start enrollment.",
        ),
      )
      .finally(() => setEnrolling(false));
  }, []);

  useEffect(() => {
    if (enrollFirst) startEnroll();
  }, [enrollFirst, startEnroll]);

  const verify = () => {
    const submitted = recoveryMode ? recoveryCode.trim() : code;
    if (recoveryMode ? submitted.length < 8 : code.length !== 6) {
      setError(
        recoveryMode
          ? "Enter one of your recovery codes (XXXX-XXXX-XXXX)."
          : "Enter the 6-digit code from your authenticator app.",
      );
      return;
    }
    setBusy(true);
    setError(null);
    totpVerify(submitted)
      .then((result) => {
        if (result.recovery_codes && result.recovery_codes.length > 0) {
          setRecoveryCodes(result.recovery_codes);
        } else {
          toast("Authenticator verified");
          onVerified();
        }
      })
      .catch((err: unknown) => {
        if (err instanceof ApiError && err.isTotpNotEnrolled && !enrollment) {
          startEnroll();
          setError("No authenticator is enrolled yet — set one up below.");
        } else if (err instanceof ApiError && err.code === "totp_locked") {
          setError(
            err.lockedUntil
              ? `Too many incorrect codes. Try again after ${new Date(err.lockedUntil).toLocaleTimeString("en-GB")}.`
              : "Too many incorrect codes. Wait a few minutes and try again.",
          );
        } else {
          setError(
            err instanceof ApiError
              ? err.message
              : "That code did not verify. Try the next one.",
          );
        }
        setCode("");
        setRecoveryCode("");
      })
      .finally(() => setBusy(false));
  };

  if (recoveryCodes) {
    return (
      <GateCard>
        <h1>Save your recovery codes</h1>
        <p className="gate-sub">
          Shown once. Store them in your password manager — they are the only
          way back in if you lose your authenticator.
        </p>
        <ul className="recovery-list mono">
          {recoveryCodes.map((recoveryCode) => (
            <li key={recoveryCode}>{recoveryCode}</li>
          ))}
        </ul>
        <CopyButton text={recoveryCodes.join("\n")} label="Copy all codes" />
        <button
          type="button"
          className="btn btn-primary btn-block"
          onClick={onVerified}
        >
          I saved them — open console
        </button>
      </GateCard>
    );
  }

  const secret = enrollment?.secret;
  const otpauth = enrollment?.otpauth_uri;

  return (
    <GateCard>
      <h1>{enrollment ? "Set up your authenticator" : "Verify it's you"}</h1>
      <p className="gate-sub">
        Signed in as @{user.login ?? "owner"}.
        {enrollFirst
          ? " Enroll an authenticator to protect the console with a second factor."
          : " Niuna Console needs a second factor before it opens."}
      </p>

      {enrolling && <p className="gate-note">Preparing enrollment…</p>}

      {enrollment && (
        <div className="enroll-box">
          <p>
            Add this secret to your authenticator app (manual entry), then
            enter the 6-digit code it shows.
          </p>
          {secret && (
            <div className="enroll-secret">
              <code className="mono">{secret}</code>
              <CopyButton text={secret} />
            </div>
          )}
          {otpauth && (
            <div className="enroll-uri">
              <code className="mono">{otpauth}</code>
              <CopyButton text={otpauth} label="Copy otpauth URI" />
            </div>
          )}
        </div>
      )}

      {recoveryMode ? (
        <>
          <span className="gate-label">Recovery code</span>
          <input
            className="recovery-input mono"
            value={recoveryCode}
            onChange={(event) => setRecoveryCode(event.target.value)}
            placeholder="XXXX-XXXX-XXXX"
            autoComplete="one-time-code"
            disabled={busy}
            aria-label="Recovery code"
          />
          <p className="gate-note">
            One-time code from enrollment. It elevates this session only;
            re-enroll afterwards to replace your authenticator.
          </p>
        </>
      ) : (
        <>
          <span className="gate-label">Authenticator code</span>
          <DigitBoxes value={code} onChange={setCode} disabled={busy} />
          <p className="gate-note">Enter the 6-digit code from your authenticator app.</p>
        </>
      )}
      {error && (
        <p className="form-error" role="alert">
          {error}
        </p>
      )}
      <button
        type="button"
        className="btn btn-primary btn-block"
        disabled={
          busy || (recoveryMode ? recoveryCode.trim().length < 8 : code.length !== 6)
        }
        onClick={verify}
      >
        {busy ? "Verifying…" : "Verify & open console"}
      </button>
      {!enrollment && !enrolling && (
        <button
          type="button"
          className="link-btn gate-link"
          onClick={() => {
            setRecoveryMode(!recoveryMode);
            setError(null);
          }}
        >
          {recoveryMode
            ? "Use authenticator code instead"
            : "Lost your authenticator? Use a recovery code"}
        </button>
      )}
      <button type="button" className="link-btn gate-link" onClick={onSignOut}>
        Sign out
      </button>
    </GateCard>
  );
}
