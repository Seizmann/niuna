// Per-repository autonomy boundaries (owner decisions, 2026-12-25).
//
// Niuna is comment-only by default. Three opt-in toggles per
// repository — all default off, each enabled individually in the
// dashboard — let it act beyond comments:
//   auto_fix     Free and Pro. Commits fixes directly to the PR
//                branch after a review (or via `@rexio-niuna fix`);
//                each fix counts as 1 review.
//   auto_approve Pro only. Approves only when the latest review has
//                no Critical or Warning findings.
//   auto_merge   Pro only. Merges only when CI passes, there are no
//                Critical or Warning findings, and the PR is
//                approved. Branch protection is never bypassed.
//
// The backend enforces the same rules (enabling approve/merge on
// the free plan answers 403 `pro_feature_required`); this module
// only decides what the dashboard renders and asks before saving.

import type { Plan } from "@/lib/api";

export type AutonomyKey = "auto_fix" | "auto_approve" | "auto_merge";

export interface AutonomySettings {
  auto_fix: boolean;
  auto_approve: boolean;
  auto_merge: boolean;
}

/** Defaults for a repository that has never opted in: all off. */
export const AUTONOMY_DEFAULTS: AutonomySettings = {
  auto_fix: false,
  auto_approve: false,
  auto_merge: false,
};

export interface AutonomyToggle {
  key: AutonomyKey;
  label: string;
  description: string;
  /** Pro-only toggles are locked on the free plan. */
  proOnly: boolean;
  /** Enabling asks for confirmation first (approve/merge). */
  confirmOnEnable: boolean;
  confirmTitle?: string;
  confirmBody?: string;
  confirmLabel?: string;
}

export const AUTONOMY_TOGGLES: AutonomyToggle[] = [
  {
    key: "auto_fix",
    label: "Auto-fix",
    description:
      "After a review with Critical or Warning findings, Niuna commits fixes directly to the pull request branch. You can also ask with @rexio-niuna fix. Each fix counts as 1 review. Never on fork, draft, or bot pull requests, and at most 3 attempts per pull request.",
    proOnly: false,
    confirmOnEnable: false,
  },
  {
    key: "auto_approve",
    label: "Auto-approve",
    description:
      "Niuna approves a pull request only when its latest review has no Critical or Warning findings.",
    proOnly: true,
    confirmOnEnable: true,
    confirmTitle: "Enable auto-approve?",
    confirmBody:
      "Niuna will approve pull requests in this repository when its latest review has no Critical or Warning findings. An approval from Niuna can satisfy a required-review rule in branch protection. You can turn this off at any time; approvals already submitted stay submitted.",
    confirmLabel: "Enable auto-approve",
  },
  {
    key: "auto_merge",
    label: "Auto-merge",
    description:
      "Niuna merges a pull request only when all CI checks pass, its latest review has no Critical or Warning findings, and the pull request is approved. Branch protection is never bypassed.",
    proOnly: true,
    confirmOnEnable: true,
    confirmTitle: "Enable auto-merge?",
    confirmBody:
      "Niuna will merge pull requests in this repository by itself as soon as all CI checks pass, its latest review has no Critical or Warning findings, and the pull request is approved — no human needs to press the merge button. Branch protection rules still apply and are never bypassed. You can turn this off at any time; merges already done cannot be undone from here.",
    confirmLabel: "Enable auto-merge",
  },
];

export function autonomyToggle(key: AutonomyKey): AutonomyToggle {
  const toggle = AUTONOMY_TOGGLES.find((entry) => entry.key === key);
  if (!toggle) throw new Error(`unknown autonomy toggle: ${key}`);
  return toggle;
}

/**
 * A Pro-only toggle is locked on the free plan while it is off.
 * If it is somehow on (for example after a downgrade), turning it
 * off must stay possible — the backend always accepts disabling.
 */
export function isAutonomyLocked(
  plan: Plan,
  key: AutonomyKey,
  current: boolean,
): boolean {
  return autonomyToggle(key).proOnly && plan !== "paid" && !current;
}

export type AutonomyAction =
  | { type: "locked" }
  | { type: "confirm"; value: true }
  | { type: "set"; value: boolean };

/**
 * What a toggle click should do: nothing (locked on free plan),
 * ask for confirmation first (enabling approve/merge), or apply
 * the new value to the draft immediately.
 */
export function autonomyToggleAction(
  plan: Plan,
  key: AutonomyKey,
  current: boolean,
): AutonomyAction {
  if (isAutonomyLocked(plan, key, current)) return { type: "locked" };
  const next = !current;
  if (next && autonomyToggle(key).confirmOnEnable) {
    return { type: "confirm", value: true };
  }
  return { type: "set", value: next };
}
