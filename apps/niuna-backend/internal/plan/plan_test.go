package plan

import (
	"testing"
	"time"
)

func ptr(t time.Time) *time.Time { return &t }

func TestEffective(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name   string
		stored string
		ends   *time.Time
		want   string
	}{
		{"stored paid, no trial", "paid", nil, "paid"},
		{"stored paid, expired trial", "paid", ptr(now.Add(-time.Hour)), "paid"},
		{"free, no trial", "free", nil, "free"},
		{"free, active trial", "free", ptr(now.Add(7 * 24 * time.Hour)), "paid"},
		{"free, trial ends exactly now", "free", ptr(now), "free"},
		{"free, expired trial", "free", ptr(now.Add(-time.Second)), "free"},
		{"unknown stored fails closed", "enterprise", nil, "free"},
		{"unknown stored, active trial", "enterprise", ptr(now.Add(time.Hour)), "paid"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Effective(tc.stored, tc.ends, now); got != tc.want {
				t.Fatalf("Effective(%q, %v) = %q, want %q", tc.stored, tc.ends, got, tc.want)
			}
		})
	}
}

func TestTrialActiveAndDaysLeft(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name   string
		ends   *time.Time
		active bool
		days   int
	}{
		{"nil", nil, false, 0},
		{"just claimed (7 days)", ptr(now.Add(TrialDuration)), true, 7},
		{"6 days 23 hours left rounds up", ptr(now.Add(6*24*time.Hour + 23*time.Hour)), true, 7},
		{"exactly 6 days left", ptr(now.Add(6 * 24 * time.Hour)), true, 6},
		{"one hour left", ptr(now.Add(time.Hour)), true, 1},
		{"one second left", ptr(now.Add(time.Second)), true, 1},
		{"ends now", ptr(now), false, 0},
		{"expired", ptr(now.Add(-24 * time.Hour)), false, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := TrialActive(tc.ends, now); got != tc.active {
				t.Fatalf("TrialActive = %v, want %v", got, tc.active)
			}
			if got := DaysLeft(tc.ends, now); got != tc.days {
				t.Fatalf("DaysLeft = %d, want %d", got, tc.days)
			}
		})
	}
}
