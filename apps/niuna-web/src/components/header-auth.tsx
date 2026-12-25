"use client";

import Link from "next/link";
import { useEffect, useState } from "react";

import { Avatar } from "@/components/avatar";
import { GithubIcon } from "@/components/icons";
import { fetchMe, signInUrl, type DashboardUser } from "@/lib/api";

/**
 * Auth-aware landing header action.
 *
 * Checks the session through /api/v1/me (cookie credentials). While
 * checking it renders a neutral placeholder with the same footprint
 * to avoid layout flicker; signed-in users get a Dashboard button
 * with their GitHub avatar, everyone else Sign in with GitHub.
 */
export function HeaderAuth() {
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

  if (user === undefined) {
    return (
      <span className="btn btn-ghost btn-nav btn-nav-placeholder" aria-hidden="true">
        <GithubIcon size={16} /> Sign in with GitHub
      </span>
    );
  }
  if (user) {
    return (
      <Link className="btn btn-ghost btn-nav" href="/dashboard">
        <Avatar login={user.login} avatarUrl={user.avatar_url} size={22} />
        Dashboard
      </Link>
    );
  }
  return (
    <a className="btn btn-ghost btn-nav" href={signInUrl("/dashboard")}>
      <GithubIcon size={16} /> Sign in with GitHub
    </a>
  );
}
