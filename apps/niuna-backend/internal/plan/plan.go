// Package plan resolves an installation's effective plan.
//
// installations.plan is the stored (billing) plan: Polar webhooks and
// manual grants flip it between "free" and "paid". Non-billing Pro
// entitlements live in the pro_grants ledger (owner decisions
// 2026-12-26): the star trial, referral rewards, admin gifts, and
// creator invites. installations.grant_ends_at is the denormalized
// max ends_at over non-revoked grants; trial_ends_at keeps recording
// the one-time star-trial claim. While a trial or any grant is
// active the effective plan is "paid" for every enforcement and
// display purpose (review limit, model tier, active-repository cap,
// Pro autonomy toggles). The only places that must keep reading the
// stored plan are billing itself: a trial/grant user may still buy
// Pro, and Polar/manual-plan protection is about the stored value.
package plan

import "time"

// TrialDuration is the length of the star-for-Pro trial.
const TrialDuration = 7 * 24 * time.Hour

// TrialActive reports whether a trial ending at trialEndsAt is still
// running at now. The end is exclusive: at exactly trialEndsAt the
// trial is over.
func TrialActive(trialEndsAt *time.Time, now time.Time) bool {
	return trialEndsAt != nil && trialEndsAt.After(now)
}

// GrantActive reports whether a Pro grant ending at grantEndsAt
// (installations.grant_ends_at, the max non-revoked grant end) is
// still running at now. The end is exclusive, like the trial.
func GrantActive(grantEndsAt *time.Time, now time.Time) bool {
	return grantEndsAt != nil && grantEndsAt.After(now)
}

// Effective returns the plan every limit/feature check must use:
// "paid" when the stored plan is paid, a star trial is active, or a
// Pro grant is active, otherwise "free". Unknown stored values fail
// closed to "free" unless a trial/grant covers them.
func Effective(stored string, trialEndsAt, grantEndsAt *time.Time, now time.Time) string {
	if stored == "paid" || TrialActive(trialEndsAt, now) ||
		GrantActive(grantEndsAt, now) {
		return "paid"
	}
	return "free"
}

// DaysLeft is the whole days remaining until endsAt, rounded up, so
// a grant claimed moments ago for 7 days reports 7 and one ending in
// an hour reports 1. Zero when endsAt is nil or already past.
func DaysLeft(endsAt *time.Time, now time.Time) int {
	if endsAt == nil || !endsAt.After(now) {
		return 0
	}
	remaining := endsAt.Sub(now)
	days := int(remaining / (24 * time.Hour))
	if remaining%(24*time.Hour) != 0 {
		days++
	}
	return days
}

// LaterEndsAt returns the later of two entitlement ends (trial vs
// grant), nil only when both are nil. Dashboard grant blocks report
// this max so a stacked gift never appears to shorten Pro.
func LaterEndsAt(a, b *time.Time) *time.Time {
	switch {
	case a == nil:
		return b
	case b == nil:
		return a
	case b.After(*a):
		return b
	default:
		return a
	}
}
