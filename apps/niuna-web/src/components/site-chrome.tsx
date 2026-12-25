import Image from "next/image";
import Link from "next/link";

import { HeaderAuth } from "@/components/header-auth";
import { GITHUB_APP_URL, LEGAL_LINKS, NAV_LINKS, SUPPORT_EMAIL } from "@/lib/site";

function Logo() {
  return (
    <Link className="logo" href="/" aria-label="RexiO Niuna home">
      <Image src="/niuna-avatar.png" alt="" width={34} height={34} />
      RexiO Niuna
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
            <p>A second reviewer on every pull request. Comments only, in English or Bangla.</p>
          </div>
          <nav aria-label="Product">
            <h4>Product</h4>
            <ul>
              <li><Link href="/#product">Features</Link></li>
              <li><Link href="/#commands">Commands</Link></li>
              <li><Link href="/#pricing">Pricing</Link></li>
            </ul>
          </nav>
          <nav aria-label="Resources">
            <h4>Resources</h4>
            <ul>
              <li><Link href="/docs">Docs</Link></li>
              <li><a href={GITHUB_APP_URL}>GitHub App</a></li>
              <li><Link href="/dashboard">Dashboard</Link></li>
              <li><a href={`mailto:${SUPPORT_EMAIL}`}>Support</a></li>
            </ul>
          </nav>
          <nav aria-label="Legal">
            <h4>Legal</h4>
            <ul>
              {LEGAL_LINKS.map(({ href, label }) => (
                <li key={href}>
                  <Link href={href}>{label}</Link>
                </li>
              ))}
            </ul>
          </nav>
        </div>
        <p className="footer-bottom">© 2026 SpritexAI · RexiO Niuna · Code never stored</p>
      </div>
    </footer>
  );
}
