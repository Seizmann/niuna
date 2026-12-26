"use client";

import Link from "next/link";
import { useEffect, useState } from "react";

import { ArrowIcon, GithubIcon } from "@/components/icons";
import { fetchMe, signInUrl, type DashboardUser } from "@/lib/api";

/**
 * Account-first primary CTA (owner decision, 2026-12-26): Niuna
 * starts with a free website account, not a bare GitHub install.
 * Signed-out visitors get "Get Started" into the GitHub sign-in
 * flow; signed-in users get "Dashboard". While the session check
 * runs it renders the signed-out label as a neutral placeholder
 * with the same footprint.
 */
export function PrimaryCta() {
  const [user, setUser] = useState<DashboardUser | null | undefined>(undefined);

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

  if (user) {
    return (
      <Link className="btn btn-primary" href="/dashboard">
        Dashboard <ArrowIcon />
      </Link>
    );
  }
  return (
    <a className="btn btn-primary" href={signInUrl("/dashboard")}>
      <GithubIcon /> Get Started
    </a>
  );
}
