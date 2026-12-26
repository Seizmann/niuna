package review

import "fmt"

// Animated status banners (owner decision, 2026-12-25). Every public
// Niuna comment header carries one of these banners: the B2 bubble
// icon plus the "Niuna." wordmark (Fraunces serif, emerald period) on
// the dark brand background, with a state pill. The assets are
// self-contained animated SVGs (SMIL only — no scripts, no external
// references) committed under assets/ in this repository and served
// to GitHub through raw.githubusercontent.com pinned to main, so a
// banner renders in any repository Niuna is installed on, including
// forks. The URLs only resolve once the assets are on main; until
// then GitHub shows the alt text.
//
// Public output must never expose the configured AI model name/ID;
// banners carry only the product name and state, and link the public
// site like the comment footers do.
const bannerBaseURL = "https://raw.githubusercontent.com/Seizmann/niuna/main/assets/"

// Banner states. The state strings double as the reviews.status_state
// values recorded for the one status comment per PR.
const (
	BannerHeader    = "header"
	StatusReviewing = "reviewing"
	StatusReviewed  = "reviewed"
	StatusFixing    = "fixing"
	StatusFixed     = "fixed"
	StatusFailed    = "failed"
	StatusSignup    = "signup_required"
	// Status-line states appended to the reviewed summary comment.
	StatusApproved     = "approved"
	StatusMerged       = "merged"
	StatusMergeRefused = "merge_refused"
)

// bannerAsset maps a banner/state to its committed SVG asset and the
// alt text GitHub shows when the image cannot load.
func bannerAsset(state string) (file, alt string) {
	switch state {
	case StatusReviewing:
		return "niuna-status-reviewing.svg", "Niuna. — review in progress"
	case StatusFixing:
		return "niuna-status-fixing.svg", "Niuna. — fix in progress"
	case StatusReviewed, StatusFixed, StatusApproved, StatusMerged:
		return "niuna-status-done.svg", "Niuna. — complete"
	case StatusSignup:
		return "niuna-status-signup.svg", "Niuna. — create your free account to start"
	case StatusFailed, StatusMergeRefused:
		return "niuna-status-failed.svg", "Niuna. — needs attention"
	default:
		return "niuna-banner.svg", "Niuna. — RexiO Niuna, AI code review"
	}
}

// BannerMarkdown renders the banner header for one comment. The width
// keeps the 1200x220 asset readable in a PR timeline without pushing
// the comment body far down; inline comments pass a smaller width.
func BannerMarkdown(state string, width int) string {
	file, alt := bannerAsset(state)
	if width <= 0 {
		width = 640
	}
	return fmt.Sprintf(
		`<a href="https://niuna.rexio.pro"><img src="%s%s" alt="%s" width="%d"></a>`,
		bannerBaseURL, file, alt, width)
}

// bannerHeader is the standard comment header: banner plus a blank
// line before the heading/body.
func bannerHeader(state string) string {
	return BannerMarkdown(state, 640) + "\n\n"
}
