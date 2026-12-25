"use client";

import Image from "next/image";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { useState, type ReactNode } from "react";

import {
  DashboardProvider,
  ErrorPanel,
  LoadingPanel,
  SignInPrompt,
  useDashboard,
} from "@/components/dashboard-provider";
import { CardIcon, FolderIcon, GearIcon, GridIcon } from "@/components/icons";
import { formatDate, planLabel } from "@/lib/api";

const NAV = [
  { href: "/dashboard", label: "Overview", short: "Overview", Icon: GridIcon },
  { href: "/dashboard/repositories", label: "Repositories", short: "Repos", Icon: FolderIcon },
  { href: "/dashboard/billing", label: "Billing", short: "Billing", Icon: CardIcon },
  { href: "/dashboard/settings", label: "Settings", short: "Settings", Icon: GearIcon },
];

const TITLES: Record<string, [string, string]> = {
  "/dashboard": ["Overview", "niuna.rexio.pro/dashboard"],
  "/dashboard/repositories": ["Repositories", "Per-repository settings"],
  "/dashboard/billing": ["Billing", "Plan, usage and invoices"],
  "/dashboard/settings": ["Settings", "Account and installations"],
};

function initial(login: string | undefined): string {
  return (login?.trim().charAt(0) || "N").toUpperCase();
}

function DashboardShell({ children }: { children: ReactNode }) {
  const pathname = usePathname();
  const [title, defaultCrumb] = TITLES[pathname] ?? TITLES["/dashboard"];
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

  const usage = overview?.usage ?? null;
  const plan = overview?.plan ?? selected?.plan ?? null;
  const crumb =
    pathname === "/dashboard/repositories" && overview
      ? `${overview.repositories.active} active of ${
          overview.repositories.limit ?? "unlimited"
        } on the ${planLabel(plan)} plan`
      : defaultCrumb;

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

  return (
    <div className="dash">
      <aside className="sidebar">
        <Link className="logo" href="/" aria-label="RexiO Niuna home">
          <Image src="/niuna-avatar.png" alt="" width={34} height={34} />
          RexiO Niuna
        </Link>
        <div className="install-wrap">
          <button
            className="install-switch"
            type="button"
            aria-label="Switch installation"
            aria-haspopup={installations.length > 1 ? "listbox" : undefined}
            aria-expanded={installations.length > 1 ? menuOpen : undefined}
            onClick={() => {
              if (installations.length > 1) setMenuOpen((open) => !open);
            }}
          >
            <span className="avatar" aria-hidden="true">
              {initial(selected?.account_login ?? user?.login)}
            </span>
            <span>
              <b>{selected?.account_login ?? user?.login ?? "Niuna"}</b>
              <small>
                {selected
                  ? `${selected.account_type === "organization" ? "Organization" : "Personal"} · ${planLabel(selected.plan)} plan`
                  : "No installation yet"}
              </small>
            </span>
            <span className="chev" aria-hidden="true">⌄</span>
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
                  <span className="avatar" aria-hidden="true">
                    {initial(installation.account_login)}
                  </span>
                  <span>
                    <b>{installation.account_login}</b>
                    <small>
                      {installation.account_type === "organization"
                        ? "Organization"
                        : "Personal"}{" "}
                      · {planLabel(installation.plan)} plan
                    </small>
                  </span>
                </button>
              ))}
            </div>
          ) : null}
        </div>
        <nav className="side-nav" aria-label="Dashboard">
          {NAV.map(({ href, label, Icon }) => (
            <Link key={href} href={href} aria-current={pathname === href ? "page" : undefined}>
              <Icon size={19} /> {label}
            </Link>
          ))}
        </nav>
        {usage ? (
          <div className="side-usage">
            <span className="mono">Usage this cycle</span>
            <b>{usage.used} / {usage.limit} reviews</b>
            <div
              className="progress"
              role="img"
              aria-label={`${usage.used} of ${usage.limit} reviews used`}
            >
              <i style={{ width: `${Math.min(100, (usage.used / usage.limit) * 100)}%` }} />
            </div>
            <small>Resets {formatDate(usage.resets_at)}</small>
          </div>
        ) : null}
        {plan !== "paid" ? (
          <div className="side-pro">
            <span className="pro-tag">Pro</span>
            <b>500 reviews / month</b>
            <p>Unlimited repositories</p>
            <Link className="btn btn-primary" href="/dashboard/billing">Upgrade — $9/mo</Link>
          </div>
        ) : null}
        <p className="side-copy">© 2026 SpritexAI</p>
      </aside>

      <div className="dash-main">
        <div className="mobile-head">
          <Link className="logo" href="/" aria-label="RexiO Niuna home">
            <Image src="/niuna-avatar.png" alt="" width={30} height={30} />
            RexiO Niuna
          </Link>
          <span className="free-chip-mobile">{planLabel(plan)}</span>
        </div>
        <header className="topbar">
          <div>
            <h1>{title}</h1>
            <p className="crumb">{crumb}</p>
          </div>
          <span className="plan-badge">{planLabel(plan)} plan</span>
          <span className="user-chip">
            <span className="avatar" aria-hidden="true">{initial(user?.login)}</span>{" "}
            {user?.login ?? "Guest"}
          </span>
        </header>
        <div className="dash-content">{content}</div>
      </div>

      <nav className="bottom-nav" aria-label="Dashboard">
        {NAV.map(({ href, short, Icon }) => (
          <Link key={href} href={href} aria-current={pathname === href ? "page" : undefined}>
            <Icon size={23} />
            {short}
          </Link>
        ))}
      </nav>
    </div>
  );
}

export default function DashboardLayout({ children }: { children: ReactNode }) {
  return (
    <DashboardProvider>
      <DashboardShell>{children}</DashboardShell>
    </DashboardProvider>
  );
}
