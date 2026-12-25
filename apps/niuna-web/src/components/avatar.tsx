"use client";

import Image from "next/image";
import { useState } from "react";

/**
 * GitHub profile picture with an initial-letter fallback.
 *
 * Prefers the avatar_url returned by the API; otherwise derives
 * GitHub's public avatar redirect for the login, which works for
 * both user and organization accounts. Falls back to the initial
 * letter when there is no login or the image fails to load. The
 * failure is tracked per source, so switching accounts retries.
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
  const [failedSrc, setFailedSrc] = useState<string | null>(null);
  const cleanLogin = login?.trim();
  const src =
    avatarUrl?.trim() ||
    (cleanLogin
      ? `https://github.com/${encodeURIComponent(cleanLogin)}.png?size=${size * 2}`
      : null);

  const style = { width: size, height: size };
  if (!src || failedSrc === src) {
    return (
      <span className="avatar" style={style} aria-hidden="true">
        {(cleanLogin?.charAt(0) || "N").toUpperCase()}
      </span>
    );
  }
  return (
    <span className="avatar avatar-img" style={style} aria-hidden="true">
      <Image
        src={src}
        alt=""
        width={size}
        height={size}
        onError={() => setFailedSrc(src)}
      />
    </span>
  );
}
