import Image from "next/image";
import Link from "next/link";

import { Hero } from "@/components/hero";
import {
  ArrowIcon,
  BanIcon,
  BookIcon,
  BranchIcon,
  CheckIcon,
  DownloadIcon,
  FilterIcon,
  GithubIcon,
  GlobeIcon,
  HelpIcon,
  LayersIcon,
  ListIcon,
  LockIcon,
  RefreshIcon,
  ShieldIcon,
} from "@/components/icons";
import { Reveal } from "@/components/reveal";
import { GITHUB_APP_URL } from "@/lib/mock-data";

function Logo() {
  return (
    <Link className="logo" href="/" aria-label="RexiO Niuna home">
      <Image src="/niuna-avatar.png" alt="" width={34} height={34} />
      RexiO Niuna
    </Link>
  );
}

const freeFeatures = [
  "2 repositories",
  "50 reviews / month",
  "Auto + incremental review",
  "review · summary · explain commands",
  "English + Bangla",
];
const proFeatures = [
  "Unlimited repositories",
  "500 reviews / month",
  "Stronger review model",
  "Everything in Free",
  "Priority support",
];

export default function HomePage() {
  return (
    <main>
      <header className="hero">
        <div className="wrap">
          <nav className="nav" aria-label="Main">
            <Logo />
            <div className="nav-links">
              <a href="#product">Product</a>
              <a href="#commands">Commands</a>
              <a href="#how-it-works">How it works</a>
              <a href="#pricing">Pricing</a>
              <a href="#docs">Docs</a>
            </div>
            {/* TODO(step-8b): GitHub OAuth sign-in; links to the GitHub App page until then. */}
            <a className="btn btn-ghost btn-nav" href={GITHUB_APP_URL}>
              <GithubIcon size={16} /> Sign in with GitHub
            </a>
          </nav>
        </div>
        <Hero />
      </header>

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
                <h3>Never blocks merge</h3>
                <p>Comment-only by design. Your reviewers keep the final word.</p>
              </div>
              <span className="pill">Comment-only</span>
            </article>
          </Reveal>
        </div>
      </section>

      <section className="section commands" id="commands">
        <div className="wrap">
          <Reveal>
            <p className="eyebrow">Commands</p>
            <h2>Talk to Niuna in the PR</h2>
            <p className="sub">Three commands. That&rsquo;s the whole interface.</p>
          </Reveal>
          <div className="cmd-grid">
            {[
              [<RefreshIcon key="i" />, "@rexio-niuna review", "Force a fresh full review of the current head."],
              [<ListIcon key="i" />, "@rexio-niuna summary", "A concise summary of what this PR changes."],
              [<HelpIcon key="i" />, "@rexio-niuna explain", "Plain-language explanation, with your question answered."],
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
                <a className="btn btn-outline" href={GITHUB_APP_URL}>Start free</a>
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
              </article>
            </Reveal>
          </div>
        </div>
      </section>

      <section className="section" id="docs" style={{ paddingTop: 0 }}>
        <div className="wrap">
          <Reveal>
            <div className="final-cta">
              <h2>Let Niuna review your next pull request</h2>
              <p>
                Install in two minutes. Free for your first 2 repositories — no credit card, and
                your code is never stored.
              </p>
              <div className="hero-ctas">
                <a className="btn btn-primary" href={GITHUB_APP_URL}>
                  <GithubIcon /> Install on GitHub — free
                </a>
                <a className="btn btn-ghost" href="#commands">
                  Read the docs <ArrowIcon />
                </a>
              </div>
            </div>
          </Reveal>
        </div>
      </section>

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
                <li><a href="#product">Features</a></li>
                <li><a href="#commands">Commands</a></li>
                <li><a href="#pricing">Pricing</a></li>
              </ul>
            </nav>
            <nav aria-label="Resources">
              <h4>Resources</h4>
              <ul>
                <li><a href="#docs">Docs</a></li>
                <li><a href={GITHUB_APP_URL}>GitHub App</a></li>
                <li><Link href="/dashboard">Dashboard</Link></li>
              </ul>
            </nav>
            <nav aria-label="Legal">
              <h4>Legal</h4>
              <ul>
                <li><a href="#docs">Privacy</a></li>
                <li><a href="#docs">Terms</a></li>
              </ul>
            </nav>
          </div>
          <p className="footer-bottom">© 2026 SpritexAI · RexiO Niuna · Code never stored</p>
        </div>
      </footer>
    </main>
  );
}
