"use client";

import Image from "next/image";
import { useState } from "react";

/**
 * GitHub profile picture with an initial-letter fallback.
 *
 * Prefers the avatar_url returned by the API; otherwise derives
 * GitHub's public avatar redirect for the login, which works for
 * both user and organization accounts. Falls back to the initial
 * letter when there is no login or the image fails to load.
 */
export function Avatar({
  login,
  avatarUrl,
  size = 32,
}: {
  login: string | undefined | null;
  avatarUrl?: string | null;
  size?: number;
}) {
  const [failed, setFailed] = useState(false);
  const cleanLogin = login?.trim();
  const src =
    avatarUrl?.trim() ||
    (cleanLogin
      ? `https://github.com/${encodeURIComponent(cleanLogin)}.png?size=${size * 2}`
      : null);

  if (!src || failed) {
    return (
      <span className="avatar" aria-hidden="true">
        {(cleanLogin?.charAt(0) || "N").toUpperCase()}
      </span>
    );
  }
  return (
    <span className="avatar avatar-img" aria-hidden="true">
      <Image
        src={src}
        alt=""
        width={size}
        height={size}
        onError={() => setFailed(true)}
      />
    </span>
  );
}
