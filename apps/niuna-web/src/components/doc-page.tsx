import type { ReactNode } from "react";

import { SiteFooter, SiteNav } from "@/components/site-chrome";

/**
 * Shared shell for the docs and legal pages: dark nav header, single
 * readable column on paper, shared footer. `updated` shows a "last
 * updated" line when the page carries one (legal pages).
 */
export function DocPage({
  eyebrow,
  title,
  intro,
  updated,
  children,
}: {
  eyebrow: string;
  title: string;
  intro: string;
  updated?: string;
  children: ReactNode;
}) {
  return (
    <main>
      <header className="doc-head">
        <div className="wrap">
          <SiteNav />
          <div className="doc-head-copy">
            <p className="eyebrow doc-eyebrow">{eyebrow}</p>
            <h1>{title}</h1>
            <p className="doc-intro">{intro}</p>
            {updated ? <p className="doc-updated">Last updated: {updated}</p> : null}
          </div>
        </div>
      </header>
      <div className="wrap">
        <article className="doc">{children}</article>
      </div>
      <SiteFooter />
    </main>
  );
}
