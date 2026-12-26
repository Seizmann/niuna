"use client";

import { useEffect, useRef, useState } from "react";

import { Avatar } from "@/components/avatar";
import { SkeletonRows, StatusPill, UsageMeter, useToast } from "@/components/dashboard-ui";
import { AlertIcon, CheckIcon, CopyIcon, GiftIcon } from "@/components/icons";
import {
  formatDate,
  type ApiError,
  type GrantState,
  type ReferralResponse,
} from "@/lib/api";
import {
  REFERRAL_MILESTONE_REVIEWS,
  grantDaysLabel,
  milestoneProgress,
  referralLink,
} from "@/lib/referral";

/**
 * "Pro gift until <date>" banner for an active grant (referral
 * reward days, an invite redemption, or an owner gift). Renders
 * nothing when there is no active grant.
 */
export function GrantBanner({ grant }: { grant: GrantState | null }) {
  if (!grant?.active) return null;
  return (
    <p className="notice notice-ok" role="status">
      <GiftIcon size={16} />
      <span>
        <b>
          Pro gift{grant.ends_at ? ` until ${formatDate(grant.ends_at)}` : " active"}.
        </b>{" "}
        {grantDaysLabel(grant.days_left)} of Pro on this installation — unlimited
        repositories and 500 reviews a month, no card charged.
      </span>
    </p>
  );
}

/**
 * Referral card on Dashboard → Billing: the shareable link with a
 * copy button, referred/milestone/reward counts against the
 * monthly cap, and each referral's progress to the 20-review
 * milestone. Loads independently of billing so a referral outage
 * never blocks the plan panels.
 */
export function ReferralCard({
  data,
  loading,
  error,
  onRetry,
}: {
  data: ReferralResponse | null;
  loading: boolean;
  error: ApiError | null;
  onRetry: () => void;
}) {
  const toast = useToast();
  const [copied, setCopied] = useState(false);
  const copyTimer = useRef<number | undefined>(undefined);

  useEffect(() => () => window.clearTimeout(copyTimer.current), []);

  async function copyLink(link: string) {
    try {
      await navigator.clipboard.writeText(link);
      setCopied(true);
      toast("Referral link copied");
      window.clearTimeout(copyTimer.current);
      copyTimer.current = window.setTimeout(() => setCopied(false), 2400);
    } catch {
      toast("Copy failed — select the link and copy it manually", "danger");
    }
  }

  return (
    <section className="panel referral-card" aria-labelledby="referrals">
      <div className="card-head">
        <div>
          <h2 id="referrals">
            <span className="referral-mark" aria-hidden="true">
              <GiftIcon size={17} />
            </span>
            Refer friends, earn Pro days
          </h2>
          <p className="panel-sub">
            Share your link. When a referred installation completes{" "}
            {REFERRAL_MILESTONE_REVIEWS} reviews, that milestone earns you Pro
            reward days — up to {data?.cap_days ?? 30} reward days a month.
          </p>
        </div>
        {data && data.milestones_reached > 0 ? (
          <span className="dash-chip dash-chip-pro">
            {data.milestones_reached} milestone{data.milestones_reached === 1 ? "" : "s"} reached
          </span>
        ) : null}
      </div>

      {loading && !data ? (
        <SkeletonRows rows={3} label="Loading referrals" />
      ) : error && !data ? (
        <p className="notice notice-warn" role="alert">
          <AlertIcon size={16} />
          <span>
            <b>Referrals could not load.</b> {error.message}{" "}
            <button type="button" className="referral-retry" onClick={onRetry}>
              Try again
            </button>
          </span>
        </p>
      ) : data ? (
        <>
          <div className="referral-link-row">
            <label className="sr-only" htmlFor="referral-link">
              Your referral link
            </label>
            <input
              id="referral-link"
              className="referral-link mono"
              readOnly
              value={referralLink(data)}
              onFocus={(event) => event.currentTarget.select()}
            />
            <button
              type="button"
              className="btn btn-primary btn-small referral-copy"
              onClick={() => void copyLink(referralLink(data))}
            >
              {copied ? <CheckIcon size={14} /> : <CopyIcon size={14} />}
              {copied ? "Copied" : "Copy link"}
            </button>
          </div>

          <div className="referral-stats">
            <div className="referral-stat">
              <span className="kpi-label">Referred</span>
              <b>{data.referred_count}</b>
              <small>
                installation{data.referred_count === 1 ? "" : "s"} joined with your link
              </small>
            </div>
            <div className="referral-stat">
              <span className="kpi-label">Milestones</span>
              <b>{data.milestones_reached}</b>
              <small>
                reached {REFERRAL_MILESTONE_REVIEWS} completed reviews
              </small>
            </div>
            <div className="referral-stat referral-stat-wide">
              <span className="kpi-label">Reward days this month</span>
              <b>
                {data.reward_days_this_month}
                <small> / {data.cap_days}</small>
              </b>
              <UsageMeter
                used={data.reward_days_this_month}
                limit={data.cap_days}
                forceTone="ok"
                label={`${data.reward_days_this_month} of ${data.cap_days} reward days earned this month`}
              />
            </div>
          </div>

          {data.referrals.length === 0 ? (
            <p className="muted referral-empty">
              No referrals yet. Share your link with a team that ships pull
              requests — progress toward each {REFERRAL_MILESTONE_REVIEWS}-review
              milestone will show up here.
            </p>
          ) : (
            <div className="referral-list">
              {data.referrals.map((referral) => {
                const done = milestoneProgress(referral.reviews_completed);
                const reached =
                  referral.milestone_reached || done >= REFERRAL_MILESTONE_REVIEWS;
                return (
                  <div className="referral-row" key={referral.login}>
                    <Avatar login={referral.login} size={32} />
                    <span className="review-text">
                      <b>@{referral.login}</b>
                      <small>
                        {done} of {REFERRAL_MILESTONE_REVIEWS} reviews completed
                      </small>
                    </span>
                    <span className="referral-progress">
                      <UsageMeter
                        used={done}
                        limit={REFERRAL_MILESTONE_REVIEWS}
                        forceTone="ok"
                        label={`${referral.login}: ${done} of ${REFERRAL_MILESTONE_REVIEWS} reviews completed`}
                      />
                    </span>
                    <StatusPill tone={reached ? "ok" : "muted"}>
                      {reached ? "Milestone reached" : "In progress"}
                    </StatusPill>
                  </div>
                );
              })}
            </div>
          )}
        </>
      ) : null}
    </section>
  );
}
