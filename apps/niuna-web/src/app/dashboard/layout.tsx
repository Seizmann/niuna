"use client";

import Image from "next/image";
import Link from "next/link";
import { usePathname } from "next/navigation";
import type { ReactNode } from "react";

import { CardIcon, FolderIcon, GearIcon, GridIcon } from "@/components/icons";
import { dashboardData } from "@/lib/mock-data";

const NAV = [
  { href: "/dashboard", label: "Overview", short: "Overview", Icon: GridIcon },
  { href: "/dashboard/repositories", label: "Repositories", short: "Repos", Icon: FolderIcon },
  { href: "/dashboard/billing", label: "Billing", short: "Billing", Icon: CardIcon },
  { href: "/dashboard/settings", label: "Settings", short: "Settings", Icon: GearIcon },
];

const TITLES: Record<string, [string, string]> = {
  "/dashboard": ["Overview", "niuna.rexio.pro/dashboard"],
  "/dashboard/repositories": ["Repositories", "2 active of 2 on the Free plan"],
  "/dashboard/billing": ["Billing", "Plan, usage and invoices"],
  "/dashboard/settings": ["Settings", "Account and installations"],
};

export default function DashboardLayout({ children }: { children: ReactNode }) {
  const pathname = usePathname();
  const [title, crumb] = TITLES[pathname] ?? TITLES["/dashboard"];
  const { usage, account } = dashboardData;

  return (
    <div className="dash">
      <aside className="sidebar">
        <Link className="logo" href="/" aria-label="RexiO Niuna home">
          <Image src="/niuna-avatar.png" alt="" width={34} height={34} />
          RexiO Niuna
        </Link>
        <button className="install-switch" type="button" aria-label="Switch installation">
          <span className="avatar" aria-hidden="true">S</span>
          <span>
            <b>Seizmann</b>
            <small>Personal · Free plan</small>
          </span>
          <span className="chev" aria-hidden="true">⌄</span>
        </button>
        <nav className="side-nav" aria-label="Dashboard">
          {NAV.map(({ href, label, Icon }) => (
            <Link key={href} href={href} aria-current={pathname === href ? "page" : undefined}>
              <Icon size={19} /> {label}
            </Link>
          ))}
        </nav>
        <div className="side-usage">
          <span className="mono">USAGE THIS CYCLE</span>
          <b>{usage.used} / {usage.limit} reviews</b>
          <div className="progress" role="img" aria-label={`${usage.used} of ${usage.limit} reviews used`}>
            <i style={{ width: `${(usage.used / usage.limit) * 100}%` }} />
          </div>
          <small>Resets {usage.resets}</small>
        </div>
        <div className="side-pro">
          <span className="pro-tag">Pro</span>
          <b>500 reviews / month</b>
          <p>Unlimited repositories</p>
          <Link className="btn btn-primary" href="/dashboard/billing">Upgrade — $9/mo</Link>
        </div>
        <p className="side-copy">© 2026 SpritexAI</p>
      </aside>

      <div className="dash-main">
        <div className="mobile-head">
          <Link className="logo" href="/" aria-label="RexiO Niuna home">
            <Image src="/niuna-avatar.png" alt="" width={30} height={30} />
            RexiO Niuna
          </Link>
          <span className="free-chip-mobile">Free</span>
        </div>
        <header className="topbar">
          <div>
            <h1>{title}</h1>
            <p className="crumb">{crumb}</p>
          </div>
          <span className="plan-badge">Free plan</span>
          <span className="user-chip">
            <span className="avatar" aria-hidden="true">S</span> {account.login}
          </span>
        </header>
        <div className="dash-content">{children}</div>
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
