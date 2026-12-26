import type { GrantState, Installation, ReferralResponse } from "./api";
import { SITE_URL } from "./site";

/**
 * Referral + Pro gift presentation helpers.
 *
 * A referral milestone is reached when the referred installation
 * completes this many reviews; each milestone earns Pro reward
 * days, capped per month by the backend (`cap_days`, currently
 * 30). The numbers the card shows always come from the API
 * payload — these helpers only clamp and label them.
 */
export const REFERRAL_MILESTONE_REVIEWS = 20;

/** Reviews shown against the milestone, clamped to 0–20. */
export function milestoneProgress(reviewsCompleted: number): number {
  if (!Number.isFinite(reviewsCompleted)) return 0;
  return Math.min(
    REFERRAL_MILESTONE_REVIEWS,
    Math.max(0, Math.floor(reviewsCompleted)),
  );
}

/** Shareable referral link; falls back to building it from the code. */
export function referralLink(data: Pick<ReferralResponse, "code" | "link">): string {
  if (data.link) return data.link;
  return `${SITE_URL}/r/${encodeURIComponent(data.code)}`;
}

/** "12 days left" / "1 day left" / "Ends today". */
export function grantDaysLabel(daysLeft: number): string {
  const days = Math.max(0, Math.ceil(daysLeft));
  if (days === 0) return "Ends today";
  return days === 1 ? "1 day left" : `${days} days left`;
}

/**
 * The grant to banner, if any. Prefers the payload's `grant`
 * object; when an older payload only carries
 * `installation.grant_ends_at`, a future end date still counts
 * as an active gift so the banner is not lost.
 */
export function activeGrant(
  grant: GrantState | null | undefined,
  installation?: Installation | null,
  now: Date = new Date(),
): GrantState | null {
  if (grant) return grant.active ? grant : null;
  const endsAt = installation?.grant_ends_at;
  if (!endsAt) return null;
  const ms = new Date(endsAt).getTime() - now.getTime();
  if (Number.isNaN(ms) || ms <= 0) return null;
  return { active: true, ends_at: endsAt, days_left: Math.ceil(ms / 86_400_000) };
}
