// Package plan resolves an installation's effective plan.
//
// installations.plan is the stored (billing) plan: Polar webhooks and
// manual grants flip it between "free" and "paid". The star trial
// (owner decision 2026-12-25) grants 7 days of Pro without touching
// the stored plan: trial_claimed_at/trial_ends_at record the one-time
// claim, and while the trial is active the effective plan is "paid"
// for every enforcement and display purpose (review limit, model
// tier, active-repository cap, Pro autonomy toggles). The only places
// that must keep reading the stored plan are billing itself: a trial
// user may still buy Pro, and Polar/manual-plan protection is about
// the stored value.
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

// Effective returns the plan every limit/feature check must use:
// "paid" when the stored plan is paid or a star trial is active,
// otherwise "free". Unknown stored values fail closed to "free".
func Effective(stored string, trialEndsAt *time.Time, now time.Time) string {
	if stored == "paid" || TrialActive(trialEndsAt, now) {
		return "paid"
	}
	return "free"
}

// DaysLeft is the whole days remaining in the trial, rounded up, so
// a trial claimed moments ago reports 7 and one ending in an hour
// reports 1. Zero when there is no active trial.
func DaysLeft(trialEndsAt *time.Time, now time.Time) int {
	if !TrialActive(trialEndsAt, now) {
		return 0
	}
	remaining := trialEndsAt.Sub(now)
	days := int(remaining / (24 * time.Hour))
	if remaining%(24*time.Hour) != 0 {
		days++
	}
	return days
}
