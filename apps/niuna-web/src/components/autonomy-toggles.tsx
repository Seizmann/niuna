"use client";

// Autonomy boundary toggles for the repository settings drawer
// (owner decisions, 2026-12-25). All three default off and are
// enabled individually; auto-fix is Free and Pro, auto-approve and
// auto-merge are Pro only (locked with an upgrade link on free).
// Enabling approve/merge asks for confirmation first, because the
// bot will then approve/merge pull requests that meet the stated
// conditions without a human pressing the button.

import Link from "next/link";
import { useState } from "react";

import { ConfirmDialog } from "@/components/dashboard-ui";
import { LockIcon } from "@/components/icons";
import type { Plan } from "@/lib/api";
import {
  AUTONOMY_TOGGLES,
  autonomyToggle,
  autonomyToggleAction,
  isAutonomyLocked,
  type AutonomyKey,
  type AutonomySettings,
} from "@/lib/autonomy";

export function AutonomyToggles({
  plan,
  settings,
  onChange,
}: {
  plan: Plan;
  settings: AutonomySettings;
  onChange: (key: AutonomyKey, value: boolean) => void;
}) {
  const [pending, setPending] = useState<AutonomyKey | null>(null);
  const pendingToggle = pending ? autonomyToggle(pending) : null;

  const handleToggle = (key: AutonomyKey) => {
    const action = autonomyToggleAction(plan, key, settings[key]);
    if (action.type === "locked") return;
    if (action.type === "confirm") {
      setPending(key);
      return;
    }
    onChange(key, action.value);
  };

  return (
    <fieldset className="autonomy">
      <legend className="field-label">Autonomy boundaries</legend>
      <p className="autonomy-intro">
        Niuna only comments by default. Each action below stays off
        until you enable it for this repository.
      </p>
      {AUTONOMY_TOGGLES.map((toggle) => {
        const current = settings[toggle.key];
        const locked = isAutonomyLocked(plan, toggle.key, current);
        return (
          <div
            key={toggle.key}
            className={`field toggle-row${locked ? " toggle-row-locked" : ""}`}
          >
            <div>
              <span className="field-label autonomy-label">
                {toggle.label}
                {toggle.proOnly ? (
                  <span className="dash-chip dash-chip-pro">Pro</span>
                ) : null}
              </span>
              <p>{toggle.description}</p>
              {locked ? (
                <p className="autonomy-locked">
                  <LockIcon size={13} /> Pro feature.{" "}
                  <Link href="/dashboard/billing">Upgrade to Pro</Link>{" "}
                  to enable it.
                </p>
              ) : toggle.proOnly && plan !== "paid" && current ? (
                <p className="autonomy-locked">
                  <LockIcon size={13} /> Pro feature, currently on. It
                  stops acting on the Free plan; you can turn it off
                  here, and re-enabling needs{" "}
                  <Link href="/dashboard/billing">Pro</Link>.
                </p>
              ) : null}
            </div>
            <button
              type="button"
              role="switch"
              aria-checked={current}
              aria-label={toggle.label}
              aria-disabled={locked || undefined}
              disabled={locked}
              className="toggle"
              onClick={() => handleToggle(toggle.key)}
            />
          </div>
        );
      })}
      <ConfirmDialog
        open={pendingToggle !== null}
        title={pendingToggle?.confirmTitle ?? ""}
        body={<p>{pendingToggle?.confirmBody}</p>}
        confirmLabel={pendingToggle?.confirmLabel ?? "Enable"}
        danger={pending === "auto_merge"}
        onConfirm={() => {
          if (pending) onChange(pending, true);
          setPending(null);
        }}
        onCancel={() => setPending(null)}
      />
    </fieldset>
  );
}
