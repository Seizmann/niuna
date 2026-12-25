"use client";

import { useState } from "react";

import { AlertIcon, CheckIcon, ExternalIcon, GithubIcon, StarIcon } from "@/components/icons";
import { ApiError, claimProTrial, formatDate, type Plan, type TrialState } from "@/lib/api";
import { TRIAL_REPO_NAME, TRIAL_REPO_URL, trialCardState, trialDaysLabel } from "@/lib/trial";

/**
 * "Star for 7-day Pro trial" card on Dashboard → Billing.
 *
 * States come from the billing payload's `trial` field; when the
 * field is absent (older backend) the card renders nothing.
 * Claiming is a two-step flow: star the repo on GitHub, then claim
 * here — the backend verifies the star, so a claim made before
 * GitHub propagates it answers 403 `star_required` and we ask the
 * user to retry rather than treating it as a hard failure.
 */
export function TrialCard({
  plan,
  trial,
  installationId,
  checkoutAvailable,
  checkoutBusy,
  onUpgrade,
  onClaimed,
}: {
  plan: Plan;
  trial: TrialState | null | undefined;
  installationId: string | null;
  checkoutAvailable: boolean;
  checkoutBusy: boolean;
  onUpgrade: () => void;
  /** Refresh billing data; `claimed` is true only on a fresh claim. */
  onClaimed: (claimed: boolean) => void;
}) {
  const [claiming, setClaiming] = useState(false);
  const [message, setMessage] = useState<{ kind: "warn" | "danger" | "ok"; text: string } | null>(
    null,
  );
  const state = trialCardState(plan, trial);
  if (state === "hidden" || !trial) return null;

  async function claim() {
    setClaiming(true);
    setMessage(null);
    try {
      const { trial: claimed } = await claimProTrial(installationId);
      setMessage({
        kind: "ok",
        text: `Pro trial active — ${trialDaysLabel(claimed.days_left)}, ends ${formatDate(claimed.ends_at)}.`,
      });
      onClaimed(true);
    } catch (err) {
      if (err instanceof ApiError && err.isStarRequired) {
        setMessage({
          kind: "warn",
          text: "We couldn't see your star yet — star the repo, then claim again. GitHub can take a moment to register it.",
        });
      } else if (err instanceof ApiError && err.code === "trial_already_claimed") {
        setMessage({ kind: "warn", text: "This trial has already been claimed." });
        onClaimed(false);
      } else if (
        err instanceof ApiError &&
        err.code === "star_verification_failed"
      ) {
        setMessage({
          kind: "warn",
          text: "We couldn't verify your star on GitHub right now — please retry in a minute.",
        });
      } else if (err instanceof ApiError && err.code === "already_paid") {
        setMessage({ kind: "ok", text: "You're already on Pro — no trial needed." });
        onClaimed(false);
      } else {
        setMessage({
          kind: "danger",
          text:
            err instanceof Error
              ? err.message
              : "Claiming the trial failed. Try again in a moment.",
        });
      }
    } finally {
      setClaiming(false);
    }
  }

  const upgradeButton = (
    <button
      type="button"
      className="btn btn-primary"
      disabled={!checkoutAvailable || checkoutBusy}
      title={!checkoutAvailable ? "Polar checkout is not connected yet" : undefined}
      onClick={onUpgrade}
    >
      {checkoutBusy
        ? "Opening Polar checkout…"
        : checkoutAvailable
          ? "Upgrade to Pro — $9/month"
          : "Upgrade to Pro — checkout launching soon"}
    </button>
  );

  return (
    <section className="trial-card" aria-labelledby="pro-trial">
      <div className="trial-card-head">
        <span className="trial-mark" aria-hidden="true">
          <StarIcon size={20} />
        </span>
        <div>
          <h2 id="pro-trial">
            {state === "eligible" && "7 days of Pro, free"}
            {state === "active" && "Pro trial active"}
            {state === "expired" && "Trial ended"}
            {state === "paid" && "You're on Pro"}
          </h2>
          <p className="trial-sub">
            {state === "eligible" &&
              "Star Niuna on GitHub and unlock a full week of Pro — unlimited repositories, 500 reviews a month, the stronger model. No card required."}
            {state === "active" &&
              `Pro trial active — ${trialDaysLabel(trial.days_left)}${
                trial.ends_at ? `, ends ${formatDate(trial.ends_at)}` : ""
              }. Upgrade any time to keep Pro after the trial.`}
            {state === "expired" &&
              `Your 7-day Pro trial${
                trial.ends_at ? ` ended ${formatDate(trial.ends_at)}` : " has ended"
              }. Upgrade to get unlimited repositories and 500 reviews a month back.`}
            {state === "paid" &&
              "Thanks for supporting Niuna — your Pro plan already includes everything the trial unlocks."}
          </p>
        </div>
        {state === "active" ? (
          <span className="dash-chip dash-chip-pro trial-chip">
            Trial · {trialDaysLabel(trial.days_left)}
          </span>
        ) : null}
      </div>

      {state === "eligible" ? (
        <ol className="trial-steps">
          <li>
            <span className="trial-step-num" aria-hidden="true">1</span>
            <a
              className="btn btn-dark trial-step-btn"
              href={TRIAL_REPO_URL}
              target="_blank"
              rel="noreferrer"
            >
              <GithubIcon size={16} /> Star {TRIAL_REPO_NAME} on GitHub{" "}
              <ExternalIcon size={14} />
            </a>
          </li>
          <li>
            <span className="trial-step-num" aria-hidden="true">2</span>
            <button
              type="button"
              className="btn btn-primary trial-step-btn"
              disabled={claiming}
              aria-busy={claiming}
              onClick={() => void claim()}
            >
              <StarIcon size={16} />
              {claiming ? "Checking your star…" : "Claim 7-day Pro trial"}
            </button>
          </li>
        </ol>
      ) : null}

      {state === "active" || state === "expired" ? (
        <div className="trial-actions">{upgradeButton}</div>
      ) : null}

      {message ? (
        <p
          className={`notice trial-message ${
            message.kind === "ok"
              ? "notice-ok"
              : message.kind === "warn"
                ? "notice-warn"
                : "notice-danger"
          }`}
          role={message.kind === "danger" ? "alert" : "status"}
        >
          {message.kind === "ok" ? <CheckIcon size={16} /> : <AlertIcon size={16} />}
          <span>{message.text}</span>
        </p>
      ) : null}
    </section>
  );
}
