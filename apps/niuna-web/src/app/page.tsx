import type { Metadata } from "next";
import Link from "next/link";

import { SiteFooter, SiteNav } from "@/components/site-chrome";
import { Hero } from "@/components/hero";
import { DemoVideo } from "@/components/demo-video";
import { PrimaryCta } from "@/components/primary-cta";
import {
  ArrowIcon,
  BanIcon,
  BookIcon,
  BranchIcon,
  CheckIcon,
  DownloadIcon,
  FilterIcon,
  GlobeIcon,
  HelpIcon,
  LayersIcon,
  ListIcon,
  LockIcon,
  RefreshIcon,
  ShieldIcon,
  StarIcon,
} from "@/components/icons";
import { JsonLd } from "@/components/json-ld";
import { Reveal } from "@/components/reveal";
import { homeJsonLd, pageMetadata } from "@/lib/seo";
import { FAQ_ITEMS, SITE } from "@/lib/site";

export const metadata: Metadata = pageMetadata({
  title: "RexiO Niuna — AI code review for GitHub pull requests",
  description: SITE.description,
  path: "/",
  absoluteTitle: true,
});

const freeFeatures = [
  "2 repositories",
  "50 reviews / month",
  "Auto + incremental review",
  "review · summary · explain · fix commands",
  "Opt-in auto-fix",
  "English + Bangla",
];
const proFeatures = [
  "Unlimited repositories",
  "500 reviews / month",
  "Stronger review model",
  "Opt-in auto-approve + auto-merge",
  "Everything in Free",
  "Priority support",
];

export default function HomePage() {
  return (
    <main>
      <JsonLd data={homeJsonLd()} />
      <header className="hero">
        <div className="wrap">
          <SiteNav />
        </div>
        <Hero />
      </header>

      <section className="section demo-video-section" id="demo">
        <div className="wrap">
          <Reveal>
            <p className="eyebrow">See it in action</p>
            <h2>Watch Niuna work a pull request</h2>
            <p className="sub">
              Eighty seconds: Niuna as the verification layer between coding
              agents and your main branch — review, fix, re-check, and merge
              only within boundaries you define.
            </p>
          </Reveal>
          <Reveal>
            <figure className="demo-video-frame">
              <DemoVideo />
              <figcaption>
                Captions are burned in.{" "}
                <details className="demo-transcript">
                  <summary>Read the transcript</summary>
                  <p>
                    Coding agents can now produce pull requests faster than
                    engineering teams can review them. But writing code is no
                    longer the bottleneck. Knowing what deserves to merge is.
                    That is where Niuna belongs: the verification layer between
                    coding agents and your main branch. This pull request,
                    written with a coding agent, adds a payment webhook. The
                    tests pass. The code looks clean. Niuna reads the diff
                    against the repository&apos;s own rules, and finds what the
                    tests missed. If the payment provider retries the same
                    event, this handler will process the payment twice. Niuna
                    commits a fix: an idempotency guard that records each event
                    once, and makes every retry harmless. Then it reviews only
                    what changed. No critical findings. No warnings. Every CI
                    check passes. Because this team enabled auto-approve and
                    auto-merge for this repository, Niuna merges it. Those
                    permissions are off by default, never assumed. And when a
                    change is not safe, Niuna does not merge it. It stays with
                    the engineers, with the finding explained. Autonomy where
                    it is safe. Human judgment where it matters. Niuna is open
                    source. Star it on GitHub, and get seven days of Pro free.
                  </p>
                </details>
              </figcaption>
            </figure>
          </Reveal>
        </div>
      </section>

      <section className="section" id="product">
        <div className="wrap">
          <Reveal>
            <p className="eyebrow">Why Niuna</p>
            <h2>Review that respects your boundaries</h2>
            <p className="sub">Built for teams who want signal, not noise.</p>
          </Reveal>
          <div className="bento">
            <Reveal className="span2">
              <article className="card card-dark" style={{ height: "100%" }}>
                <div>
                  <div className="icon-tile"><LayersIcon /></div>
                  <h3>Smart incremental review</h3>
                  <p>New commits get reviewed for what changed — no duplicate comments, no noise.</p>
                </div>
                <div className="commit-list" aria-hidden="true">
                  <div className="commit">
                    <span className="ok"><CheckIcon size={15} /></span>
                    <span><span className="mono">a1b2c3d&nbsp; feat: add rate limiter</span><small>Reviewed</small></span>
                  </div>
                  <div className="commit">
                    <span className="dim">●</span>
                    <span><span className="mono">e4f5a6b&nbsp; fix: monotonic clock</span><small>Reviewing only the diff</small></span>
                  </div>
                  <div className="commit">
                    <span className="dim">●</span>
                    <span><span className="mono">9c8d7e6&nbsp; docs: update README</span><small>Skipped — no code change</small></span>
                  </div>
                </div>
              </article>
            </Reveal>
            <Reveal delay={80}>
              <article className="card" style={{ height: "100%" }}>
                <div className="icon-tile"><FilterIcon /></div>
                <h3>Severity, not spam</h3>
                <p>Summary plus up to 10 inline comments, ranked critical, warning, suggestion.</p>
              </article>
            </Reveal>
            <Reveal>
              <article className="card" style={{ height: "100%" }}>
                <div className="icon-tile"><GlobeIcon /></div>
                <h3>English + Bangla</h3>
                <p>Reviews in English by default, Bangla when your team prefers it.</p>
              </article>
            </Reveal>
            <Reveal delay={80}>
              <article className="card" style={{ height: "100%" }}>
                <div className="icon-tile"><LockIcon /></div>
                <h3>Your code stays yours</h3>
                <p>Diffs are read in memory and never stored. Metadata only, always.</p>
              </article>
            </Reveal>
            <Reveal delay={160}>
              <article className="card" style={{ height: "100%" }}>
                <div className="icon-tile"><BookIcon /></div>
                <h3>Rules-aware</h3>
                <p>Niuna reads AGENTS.md and your repo rules before it judges a change.</p>
              </article>
            </Reveal>
          </div>
          <Reveal>
            <article className="card card-wide" style={{ marginTop: 20 }}>
              <div className="icon-tile"><BanIcon /></div>
              <div>
                <h3>Your boundaries, your call</h3>
                <p>
                  Comment-only by default — Niuna never requests changes and never blocks a merge.
                  Per repository you can opt in to auto-fix (Free and Pro) and, on Pro,
                  auto-approve and auto-merge, each acting only when a review has no Critical or
                  Warning findings. Branch protection is never bypassed.
                </p>
              </div>
              <span className="pill">Opt-in autonomy</span>
            </article>
          </Reveal>
        </div>
      </section>

      <section className="section commands" id="commands">
        <div className="wrap">
          <Reveal>
            <p className="eyebrow">Commands</p>
            <h2>Talk to Niuna in the PR</h2>
            <p className="sub">Four commands. That&rsquo;s the whole interface.</p>
          </Reveal>
          <div className="cmd-grid">
            {[
              [<RefreshIcon key="i" />, "@rexio-niuna review", "Force a fresh full review of the current head."],
              [<ListIcon key="i" />, "@rexio-niuna summary", "A concise summary of what this PR changes."],
              [<HelpIcon key="i" />, "@rexio-niuna explain", "Plain-language explanation, with your question answered."],
              [<ShieldIcon key="i" />, "@rexio-niuna fix", "Commit fixes for the findings to the PR branch. Counts as 1 review; needs auto-fix enabled for the repository."],
            ].map(([icon, cmd, text], i) => (
              <Reveal key={cmd as string} delay={i * 80}>
                <article className="cmd-card" style={{ height: "100%" }}>
                  <div className="icon-tile">{icon}</div>
                  <p className="cmd-line">› {cmd}</p>
                  <p>{text}</p>
                </article>
              </Reveal>
            ))}
          </div>
        </div>
      </section>

      <section className="section" id="how-it-works">
        <div className="wrap">
          <Reveal>
            <p className="eyebrow">How it works</p>
            <h2>Up and running in minutes</h2>
            <p className="sub">No config files. No pipelines to babysit.</p>
          </Reveal>
          <div className="steps">
            {[
              [<DownloadIcon key="i" />, "Install the GitHub App", "Pick the repositories Niuna may review. Two minutes, no config files."],
              [<BranchIcon key="i" />, "Open a pull request", "Niuna reviews automatically and posts a summary with inline findings."],
              [<ShieldIcon key="i" />, "Fix, push, verify", "Incremental re-review checks your fixes against the original findings."],
            ].map(([icon, title, text], i) => (
              <Reveal key={title as string} delay={i * 80}>
                <article className="step" style={{ height: "100%" }}>
                  <div className="step-top">
                    <span className="step-num">{i + 1}</span>
                    {icon}
                  </div>
                  <h3>{title}</h3>
                  <p>{text}</p>
                </article>
              </Reveal>
            ))}
          </div>
        </div>
      </section>

      <section className="section dash-preview" id="dashboard">
        <div className="wrap">
          <Reveal>
            <p className="eyebrow">Dashboard</p>
            <h2>Usage, repositories, settings</h2>
            <p className="sub">Everything about your installation, in one calm view.</p>
          </Reveal>
          <Reveal>
            <div className="preview-shell">
              <div className="preview-card">
                <h3>Usage this cycle <span className="free-chip">Free plan</span></h3>
                <p className="big-num">32 <small>/ 50 reviews</small></p>
                <div className="progress" role="img" aria-label="32 of 50 reviews used">
                  <i style={{ width: "64%" }} />
                </div>
                <p>18 reviews left until your cycle resets.</p>
              </div>
              <div className="preview-card">
                <h3>Repositories <span>2 active</span></h3>
                <div className="repo-row"><span>acme/api</span><span className="active">● Active</span></div>
                <div className="repo-row"><span>acme/web</span><span className="active">● Active</span></div>
                <Link className="add-repo" href="/dashboard/repositories" style={{ display: "block", textAlign: "center" }}>
                  + Add repository
                </Link>
              </div>
              <div className="preview-card">
                <h3>Language <span>English · Bangla</span></h3>
                <div className="lang-toggle" aria-hidden="true">
                  <button type="button" aria-pressed="true" tabIndex={-1}>English</button>
                  <button type="button" aria-pressed="false" tabIndex={-1}>বাংলা</button>
                </div>
                <p>Reviews arrive in English by default. Switch to Bangla whenever your team prefers it.</p>
              </div>
            </div>
          </Reveal>
        </div>
      </section>

      <section className="section" id="pricing">
        <div className="wrap">
          <Reveal>
            <p className="eyebrow">Pricing</p>
            <h2>Simple pricing</h2>
            <p className="sub">Start free. Upgrade when your team needs more room.</p>
          </Reveal>
          <div className="price-grid">
            <Reveal>
              <article className="price-card" style={{ height: "100%" }}>
                <h3>Free</h3>
                <p className="price">$0 <small>forever</small></p>
                <ul>
                  {freeFeatures.map((f) => (
                    <li key={f}><span className="check"><CheckIcon /></span>{f}</li>
                  ))}
                </ul>
                <Link className="btn btn-outline" href="/dashboard">Start free</Link>
              </article>
            </Reveal>
            <Reveal delay={80}>
              <article className="price-card pro" style={{ height: "100%" }}>
                <h3>Pro <span className="popular">Most popular</span></h3>
                <p className="price">$9 <small>/ month, per installation</small></p>
                <ul>
                  {proFeatures.map((f) => (
                    <li key={f}><span className="check"><CheckIcon /></span>{f}</li>
                  ))}
                </ul>
                <Link className="btn btn-primary" href="/dashboard/billing">Upgrade to Pro</Link>
                <p className="trial-note">
                  <StarIcon size={17} />
                  <span>
                    Star the repo, get 7 days of Pro free — no card required.{" "}
                    <Link href="/dashboard/billing">Claim your trial</Link>
                  </span>
                </p>
              </article>
            </Reveal>
          </div>
        </div>
      </section>

      <section className="section" id="faq" style={{ paddingTop: 0 }}>
        <div className="wrap">
          <Reveal>
            <p className="eyebrow">FAQ</p>
            <h2>Questions, answered</h2>
            <p className="sub">
              More detail in the <Link href="/docs">documentation</Link>.
            </p>
          </Reveal>
          <dl className="faq-grid">
            {FAQ_ITEMS.map(({ q, a }) => (
              <div className="faq-item" key={q}>
                <dt>{q}</dt>
                <dd>{a}</dd>
              </div>
            ))}
          </dl>
        </div>
      </section>

      <section className="section" id="docs" style={{ paddingTop: 0 }}>
        <div className="wrap">
          <Reveal>
            <div className="final-cta">
              <h2>Let Niuna review your next pull request</h2>
              <p>
                Create your free account and install in two minutes. Free for your first 2 repositories — no credit card, and
                your code is never stored.
              </p>
              <div className="hero-ctas">
                <PrimaryCta />
                <Link className="btn btn-ghost" href="/docs">
                  Read the docs <ArrowIcon />
                </Link>
              </div>
            </div>
          </Reveal>
        </div>
      </section>

      <SiteFooter />
    </main>
  );
}
