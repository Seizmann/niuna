import type { Plan, TrialState } from "./api";

/** Repository users star to unlock the 7-day Pro trial. */
export const TRIAL_REPO_URL = "https://github.com/Seizmann/niuna";
export const TRIAL_REPO_NAME = "Seizmann/niuna";

export type TrialCardState =
  | "hidden" // old backend: no trial field
  | "eligible" // free, never claimed
  | "active" // trial running
  | "expired" // claimed, trial over, still free
  | "paid"; // stored plan is Pro

/**
 * Which trial card to show. The stored plan wins over the trial
 * (a paid user who once trialled is simply on Pro); a missing
 * trial field (older backend) hides the card entirely.
 */
export function trialCardState(
  plan: Plan | null | undefined,
  trial: TrialState | null | undefined,
): TrialCardState {
  if (!trial) return "hidden";
  if (plan === "paid") return "paid";
  if (trial.active) return "active";
  if (trial.claimed_at) return "expired";
  return trial.eligible ? "eligible" : "hidden";
}

/** "7 days left" / "1 day left" / "Ends today". */
export function trialDaysLabel(daysLeft: number): string {
  const days = Math.max(0, Math.ceil(daysLeft));
  if (days === 0) return "Ends today";
  return days === 1 ? "1 day left" : `${days} days left`;
}
