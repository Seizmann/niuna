"use client";

import Image from "next/image";
import Link from "next/link";
import { useEffect, useState } from "react";

import { CheckIcon, GiftIcon, GithubIcon, UsersIcon } from "@/components/icons";
import { Wordmark } from "@/components/wordmark";
import { fetchMe, signInUrl, type DashboardUser } from "@/lib/api";

const PRO_PERKS = [
  "500 reviews a month, unlimited repositories",
  "Summary + inline findings on every pull request",
  "English or Bangla reviews, code never stored",
];

/**
 * Landing page for a shared referral link (`/r/[code]`) or a
 * one-time invite link (`/invite/[code]`).
 *
 * The code only takes effect through GitHub sign-in: the button
 * carries it as `?ref=` / `?invite=` so the backend can set its
 * attribution cookie before the OAuth round trip. Signed-in
 * visitors go straight to the dashboard instead — except on an
 * invite, where signing in again is how the gift is applied, so
 * that stays available as the secondary action.
 */
export function InviteLanding({
  kind,
  code,
}: {
  kind: "referral" | "invite";
  code: string;
}) {
  const [user, setUser] = useState<DashboardUser | null>(null);

  useEffect(() => {
    let cancelled = false;
    fetchMe()
      .then((me) => {
        if (!cancelled) setUser(me.user);
      })
      .catch(() => {
        if (!cancelled) setUser(null);
      });
    return () => {
      cancelled = true;
    };
  }, []);

  const invite = kind === "invite";
  const signIn = signInUrl(
    "/dashboard",
    invite ? { invite: code } : { ref: code },
  );

  return (
    <div className="invite-page">
      <div className="wrap">
        <nav className="nav" aria-label="Main">
          <Link className="logo" href="/" aria-label="RexiO Niuna home">
            <Image src="/niuna-avatar.png" alt="" width={34} height={34} />
            <Wordmark />
          </Link>
          <div className="nav-links">
            <Link href="/docs">Docs</Link>
            <Link href="/#pricing">Pricing</Link>
            <Link href="/dashboard">Dashboard</Link>
          </div>
        </nav>
      </div>

      <main className="invite-main">
        <section className="invite-card" aria-labelledby="invite-title">
          <span className="invite-mark" aria-hidden="true">
            {invite ? <GiftIcon size={26} /> : <UsersIcon size={26} />}
          </span>
          <p className="invite-eyebrow">
            {invite ? "You have an invite" : "A friend referred you"}
          </p>
          <h1 id="invite-title">
            {invite
              ? "You've been invited: 30 days of Pro"
              : "Get a second reviewer on every pull request"}
          </h1>
          <p className="invite-lede">
            {invite
              ? "Sign in with GitHub to claim 30 days of RexiO Niuna Pro on your installation — the AI code-review GitHub App by SpritexAI. No card required."
              : "Someone who uses RexiO Niuna thinks your pull requests deserve a second reviewer. Sign in with GitHub, install the app, and Niuna reviews every PR automatically."}
          </p>

          <ul className="invite-perks">
            {PRO_PERKS.map((perk) => (
              <li key={perk}>
                <span aria-hidden="true">
                  <CheckIcon size={14} />
                </span>
                {perk}
              </li>
            ))}
          </ul>

          {user ? (
            <>
              <Link className="btn btn-primary invite-cta" href="/dashboard">
                Go to your dashboard
              </Link>
              {invite ? (
                <a className="invite-alt" href={signIn}>
                  Signed in as @{user.login} — sign in again to apply this invite
                </a>
              ) : (
                <p className="invite-micro">
                  You are already signed in as @{user.login}.
                </p>
              )}
            </>
          ) : (
            <a className="btn btn-primary invite-cta" href={signIn}>
              <GithubIcon size={18} />
              {invite ? "Claim 30 days of Pro with GitHub" : "Sign in with GitHub"}
            </a>
          )}

          <p className="invite-micro">
            Niuna only comments by default; fix, approve and merge stay opt-in
            per repository. Your code and diffs are never stored.
          </p>
          <p className="invite-code" aria-hidden="true">
            {invite ? "invite" : "ref"} · {code.slice(0, 64)}
          </p>
        </section>
      </main>
    </div>
  );
}
