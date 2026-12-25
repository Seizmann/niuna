import Image from "next/image";
import Link from "next/link";

import { HeaderAuth } from "@/components/header-auth";
import { Wordmark } from "@/components/wordmark";
import {
  ENTITIES,
  GITHUB_APP_URL,
  GITHUB_REPO_URL,
  LEGAL_LINKS,
  NAV_LINKS,
  SUPPORT_EMAIL,
} from "@/lib/site";

function Logo() {
  return (
    <Link className="logo" href="/" aria-label="RexiO Niuna home">
      <Image src="/niuna-avatar.png" alt="" width={34} height={34} />
      <Wordmark />
    </Link>
  );
}

/**
 * Shared dark top navigation. Used on the landing hero and on every
 * docs/legal page so the auth-aware action keeps working everywhere.
 */
export function SiteNav() {
  return (
    <nav className="nav" aria-label="Main">
      <Logo />
      <div className="nav-links">
        {NAV_LINKS.map(({ href, label }) => (
          <Link key={href} href={href}>
            {label}
          </Link>
        ))}
      </div>
      <HeaderAuth />
    </nav>
  );
}

/** Shared site footer with real docs and legal links. */
export function SiteFooter() {
  return (
    <footer>
      <div className="wrap">
        <div className="footer-grid">
          <div>
            <Logo />
            <p>A second reviewer on every pull request. Comment-only by default, autonomy opt-in, in English or Bangla. Open source under AGPL-3.0.</p>
          </div>
          <nav aria-label="Product">
            <h2>Product</h2>
            <ul>
              <li><Link href="/#product">Features</Link></li>
              <li><Link href="/#commands">Commands</Link></li>
              <li><Link href="/#pricing">Pricing</Link></li>
            </ul>
          </nav>
          <nav aria-label="Resources">
            <h2>Resources</h2>
            <ul>
              <li><Link href="/docs">Docs</Link></li>
              <li><a href={GITHUB_APP_URL}>GitHub App</a></li>
              <li><a href={GITHUB_REPO_URL}>Source code (AGPL-3.0)</a></li>
              <li><Link href="/dashboard">Dashboard</Link></li>
              <li><a href={`mailto:${SUPPORT_EMAIL}`}>Support</a></li>
            </ul>
          </nav>
          <nav aria-label="Legal">
            <h2>Legal</h2>
            <ul>
              {LEGAL_LINKS.map(({ href, label }) => (
                <li key={href}>
                  <Link href={href}>{label}</Link>
                </li>
              ))}
            </ul>
          </nav>
        </div>
        <p className="footer-bottom">
          © 2026 <a href={ENTITIES.organization.url}>SpritexAI</a> · RexiO Niuna, part of the
          RexiO ecosystem · Created by{" "}
          <a href={ENTITIES.creator.url}>{ENTITIES.creator.name}</a> · Code never stored
        </p>
      </div>
    </footer>
  );
}
