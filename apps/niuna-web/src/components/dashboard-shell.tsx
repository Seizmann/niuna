"use client";

import Image from "next/image";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { useState, useSyncExternalStore, type ReactNode } from "react";

import {
  DashboardProvider,
  ErrorPanel,
  LoadingPanel,
  SignInPrompt,
  useDashboard,
} from "@/components/dashboard-provider";
import { ToastProvider, UsageMeter } from "@/components/dashboard-ui";
import { Avatar } from "@/components/avatar";
import { Wordmark } from "@/components/wordmark";
import {
  BoltIcon,
  BookIcon,
  CardIcon,
  ChevronDownIcon,
  ChevronLeftIcon,
  ChevronRightIcon,
  FolderIcon,
  GearIcon,
  GridIcon,
} from "@/components/icons";
import { formatDate, planLabel } from "@/lib/api";
import { activeGrant } from "@/lib/referral";

const SIDEBAR_KEY = "niuna.dashboard.sidebar";
const SIDEBAR_EVENT = "niuna:sidebar";

/**
 * Collapsed state lives in localStorage (persisted preference), with
 * an auto-collapsed rail on tablet widths until the user chooses.
 * Read through useSyncExternalStore so SSR renders expanded and the
 * client snapshot applies without a setState-in-effect cascade.
 */
function sidebarSnapshot(): boolean {
  const stored = window.localStorage.getItem(SIDEBAR_KEY);
  if (stored) return stored === "collapsed";
  return window.innerWidth < 1024 && window.innerWidth > 760;
}

function subscribeSidebar(onChange: () => void): () => void {
  window.addEventListener(SIDEBAR_EVENT, onChange);
  window.addEventListener("storage", onChange);
  window.addEventListener("resize", onChange);
  return () => {
    window.removeEventListener(SIDEBAR_EVENT, onChange);
    window.removeEventListener("storage", onChange);
    window.removeEventListener("resize", onChange);
  };
}

interface NavItem {
  href: string;
  label: string;
  short: string;
  Icon: (props: { size?: number }) => ReactNode;
  count?: number;
}

const TITLES: Record<string, [string, string]> = {
  "/dashboard": ["Overview", "Your installation at a glance"],
  "/dashboard/repositories": ["Repositories", "Per-repository review settings"],
  "/dashboard/billing": ["Billing", "Plan, usage and invoices"],
  "/dashboard/settings": ["Settings", "Account and installations"],
};

function DashboardShell({ children }: { children: ReactNode }) {
  const pathname = usePathname();
  const [title, defaultSub] = TITLES[pathname] ?? TITLES["/dashboard"];
  const {
    user,
    overview,
    installations,
    selected,
    loading,
    error,
    selectInstallation,
    refresh,
  } = useDashboard();
  const [menuOpen, setMenuOpen] = useState(false);
  const collapsed = useSyncExternalStore(
    subscribeSidebar,
    sidebarSnapshot,
    () => false,
  );

  const toggleSidebar = () => {
    window.localStorage.setItem(
      SIDEBAR_KEY,
      collapsed ? "expanded" : "collapsed",
    );
    window.dispatchEvent(new Event(SIDEBAR_EVENT));
    setMenuOpen(false);
  };

  const usage = overview?.usage ?? null;
  const plan = overview?.plan ?? selected?.plan ?? null;
  // A trial/gift makes the effective plan Pro while the stored
  // plan stays Free; chips should say what is actually in effect.
  const effectivePlan = overview?.effective_plan ?? plan;
  const grantActive =
    plan !== "paid" && activeGrant(overview?.grant, selected) !== null;
  const planText = grantActive ? "Pro gift" : planLabel(effectivePlan);
  const sub =
    pathname === "/dashboard/repositories" && overview
      ? `${overview.repositories.active} active of ${
          overview.repositories.limit ?? "unlimited"
        } on the ${planText} plan · ${overview.repositories.total} connected`
      : defaultSub;

  const navSections: Array<{ section: string; items: NavItem[] }> = [
    {
      section: "Workspace",
      items: [
        { href: "/dashboard", label: "Overview", short: "Overview", Icon: GridIcon },
        {
          href: "/dashboard/repositories",
          label: "Repositories",
          short: "Repos",
          Icon: FolderIcon,
          count: overview?.repositories.total,
        },
      ],
    },
    {
      section: "Account",
      items: [
        { href: "/dashboard/billing", label: "Billing", short: "Billing", Icon: CardIcon },
        {
          href: "/dashboard/settings",
          label: "Settings",
          short: "Settings",
          Icon: GearIcon,
          count: installations.length > 0 ? installations.length : undefined,
        },
      ],
    },
  ];
  const flatNav = navSections.flatMap((group) => group.items);

  let content: ReactNode;
  if (loading && !overview) {
    content = <LoadingPanel />;
  } else if (error?.isUnauthorized) {
    content = <SignInPrompt returnTo={pathname} />;
  } else if (error) {
    content = <ErrorPanel error={error} onRetry={refresh} />;
  } else {
    content = children;
  }

  const accountName = selected?.account_login ?? user?.login ?? "Niuna";
  const accountSub = selected
    ? `${selected.account_type === "organization" ? "Org" : "Personal"} · ${planText}`
    : "No installation yet";

  return (
    <div className={`dash${collapsed ? " dash-collapsed" : ""}`}>
      <aside className="sidebar">
        <div className="side-brand">
          <Link className="logo" href="/" aria-label="RexiO Niuna home">
            <Image src="/niuna-avatar.png" alt="" width={30} height={30} />
            {!collapsed ? (
              <span className="brand-text">
                <b><Wordmark /></b>
                <span>Dashboard</span>
              </span>
            ) : null}
          </Link>
          <button
            type="button"
            className="icon-btn side-toggle"
            aria-label={collapsed ? "Expand sidebar" : "Collapse sidebar"}
            aria-expanded={!collapsed}
            title={collapsed ? "Expand sidebar" : "Collapse sidebar"}
            onClick={toggleSidebar}
          >
            {collapsed ? <ChevronRightIcon size={16} /> : <ChevronLeftIcon size={16} />}
          </button>
        </div>

        <div className="install-wrap">
          <button
            className="install-switch"
            type="button"
            aria-label={
              installations.length > 1
                ? `Switch installation, current ${accountName}`
                : `Installation ${accountName}`
            }
            aria-haspopup={installations.length > 1 ? "listbox" : undefined}
            aria-expanded={installations.length > 1 ? menuOpen : undefined}
            data-label={collapsed ? accountName : undefined}
            title={collapsed ? accountName : undefined}
            onClick={() => {
              if (installations.length > 1) setMenuOpen((open) => !open);
            }}
          >
            <Avatar
              login={selected?.account_login ?? user?.login}
              avatarUrl={selected ? null : user?.avatar_url}
              size={32}
            />
            {!collapsed ? (
              <>
                <span className="install-text">
                  <b>{accountName}</b>
                  <small>{accountSub}</small>
                </span>
                {installations.length > 1 ? (
                  <ChevronDownIcon size={15} />
                ) : null}
              </>
            ) : null}
          </button>
          {menuOpen && installations.length > 1 ? (
            <div className="install-menu" role="listbox" aria-label="Installations">
              {installations.map((installation) => (
                <button
                  key={installation.id}
                  type="button"
                  role="option"
                  aria-selected={installation.id === selected?.id}
                  onClick={() => {
                    setMenuOpen(false);
                    selectInstallation(installation.id);
                  }}
                >
                  <Avatar login={installation.account_login} size={28} />
                  <span className="install-text">
                    <b>{installation.account_login}</b>
                    <small>
                      {installation.account_type === "organization"
                        ? "Org"
                        : "Personal"}{" "}
                      ·{" "}
                      {installation.plan !== "paid" &&
                      activeGrant(null, installation)
                        ? "Pro gift"
                        : planLabel(installation.plan)}
                    </small>
                  </span>
                </button>
              ))}
            </div>
          ) : null}
        </div>

        <nav className="side-nav" aria-label="Dashboard">
          {navSections.map((group) => (
            <div key={group.section} className="side-group">
              {!collapsed ? <div className="side-section">{group.section}</div> : null}
              {group.items.map(({ href, label, Icon, count }) => (
                <Link
                  key={href}
                  href={href}
                  aria-current={pathname === href ? "page" : undefined}
                  data-label={collapsed ? label : undefined}
                  title={collapsed ? label : undefined}
                  onClick={() => setMenuOpen(false)}
                >
                  <Icon size={19} />
                  {!collapsed ? <span className="side-label">{label}</span> : null}
                  {!collapsed && count !== undefined ? (
                    <span className="side-count mono">{count}</span>
                  ) : null}
                </Link>
              ))}
            </div>
          ))}
        </nav>

        {usage && !collapsed ? (
          <div className="side-usage">
            <div className="side-usage-head">
              <span className="mono">Usage this cycle</span>
              <b className="mono">
                {usage.used} / {usage.limit}
              </b>
            </div>
            <UsageMeter
              used={usage.used}
              limit={usage.limit}
              label={`${usage.used} of ${usage.limit} reviews used`}
            />
            <small>Resets {formatDate(usage.resets_at)}</small>
          </div>
        ) : null}

        {plan !== "paid" ? (
          collapsed ? (
            <Link
              className="side-pro-rail"
              href="/dashboard/billing"
              data-label="Upgrade to Pro"
              title="Upgrade to Pro"
              aria-label="Upgrade to Pro"
            >
              <BoltIcon size={19} />
            </Link>
          ) : (
            <div className="side-pro">
              <span className="pro-tag">Pro</span>
              <b>500 reviews / month</b>
              <p>Unlimited repositories, stronger model</p>
              <Link className="btn btn-primary" href="/dashboard/billing">
                Upgrade — $9/mo
              </Link>
            </div>
          )
        ) : null}

        <div className="side-user">
          <Avatar login={user?.login} avatarUrl={user?.avatar_url} size={32} />
          {!collapsed ? (
            <span className="install-text">
              <b>{user?.display_name ?? user?.login ?? "Guest"}</b>
              <small>
                <span className="owner-dot" aria-hidden="true" />
                {user?.login ? `@${user.login}` : "Not signed in"} · {planText}
              </small>
            </span>
          ) : null}
        </div>
        {!collapsed ? <p className="side-copy">© 2026 SpritexAI</p> : null}
      </aside>

      <div className="dash-main">
        <div className="mobile-head">
          <Link className="logo" href="/" aria-label="RexiO Niuna home">
            <Image src="/niuna-avatar.png" alt="" width={28} height={28} />
            <Wordmark />
          </Link>
          <span className="mobile-head-right">
            <span className={`dash-chip ${effectivePlan === "paid" ? "dash-chip-pro" : "dash-chip-free"}`}>
              {planText}
            </span>
            <Avatar login={user?.login} avatarUrl={user?.avatar_url} size={28} />
          </span>
        </div>
        <header className="topbar">
          <nav className="crumb" aria-label="Breadcrumb">
            <span className="crumb-root">Dashboard</span>
            <span className="crumb-sep" aria-hidden="true">/</span>
            <b>{title}</b>
          </nav>
          <div className="topbar-actions">
            <Link className="topbar-link" href="/docs">
              <BookIcon size={16} /> Docs
            </Link>
            <span className={`dash-chip ${effectivePlan === "paid" ? "dash-chip-pro" : "dash-chip-free"}`}>
              {planText} plan
            </span>
            <span className="user-chip">
              <Avatar login={user?.login} avatarUrl={user?.avatar_url} size={26} />
              <span className="user-chip-name">{user?.login ?? "Guest"}</span>
            </span>
          </div>
        </header>
        <main className="dash-content">
          <div className="page-head">
            <div>
              <h1>{title}</h1>
              <p className="page-sub">{sub}</p>
            </div>
          </div>
          {content}
        </main>
      </div>

      <nav className="bottom-nav" aria-label="Dashboard">
        {flatNav.map(({ href, short, Icon }) => (
          <Link
            key={href}
            href={href}
            aria-current={pathname === href ? "page" : undefined}
          >
            <span className="bottom-nav-icon">
              <Icon size={21} />
            </span>
            {short}
          </Link>
        ))}
      </nav>
    </div>
  );
}

/** Client shell for the dashboard; the route layout adds noindex metadata. */
export function DashboardShellLayout({ children }: { children: ReactNode }) {
  return (
    <ToastProvider>
      <DashboardProvider>
        <DashboardShell>{children}</DashboardShell>
      </DashboardProvider>
    </ToastProvider>
  );
}
