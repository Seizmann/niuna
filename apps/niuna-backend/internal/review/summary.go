package review

import (
	"fmt"
	"strings"
)

// SummaryInput carries what the summary comment renderer needs. The
// comment is edited in place on re-review, so it always describes the
// latest reviewed head SHA.
type SummaryInput struct {
	Language    string // "en" or "bn"
	Result      Result
	Diff        PreparedDiff
	Incremental bool
	// FallbackFullReview notes an incremental review that fell back to a
	// full diff (force-push / unknown base).
	FallbackFullReview bool
	HeadSHA            string
	Plan               string
	InlinePosted       bool
	// DeliveryID is set for command reviews only: the summary carries
	// a hidden delivery marker so a retry after a partial failure can
	// finalize usage without rerunning the review.
	DeliveryID string
}

// RenderSummary renders the single summary comment. It discloses partial
// reviews (skipped files by name, capped list), severity counts, and a
// marketing footer linking the public site. Model names/IDs are internal
// configuration and must never appear in public GitHub output.
func RenderSummary(input SummaryInput) string {
	bn := input.Language == "bn"
	critical, warning, suggestion := SeverityCounts(input.Result.Findings)

	var b strings.Builder
	b.WriteString(statusMarker)
	b.WriteString("\n")
	if input.DeliveryID != "" {
		b.WriteString(reviewDeliveryMarker(input.DeliveryID, input.HeadSHA))
		b.WriteString("\n")
	}
	b.WriteString(bannerHeader(StatusReviewed))
	b.WriteString("## RexiO Niuna review\n\n")
	if input.Result.Summary != "" {
		b.WriteString(input.Result.Summary)
		b.WriteString("\n\n")
	}

	if len(input.Result.Findings) == 0 {
		if bn {
			b.WriteString("কোনো সমস্যা পাইনি — এই পরিবর্তনে actionable issue নেই। ✅\n")
		} else {
			b.WriteString("No issues found — nothing actionable in this change. ✅\n")
		}
	} else {
		if bn {
			fmt.Fprintf(&b, "**Findings:** 🔴 %d critical · 🟠 %d warning · 🔵 %d suggestion\n",
				critical, warning, suggestion)
			if input.InlinePosted {
				b.WriteString("\nবিস্তারিত inline comment-এ দেওয়া আছে।\n")
			} else {
				b.WriteString("\nInline comment পোস্ট করা যায়নি, তাই findings এখানেই দিলাম:\n\n")
				writeFindingsList(&b, input.Result.Findings, input.Language)
			}
		} else {
			fmt.Fprintf(&b, "**Findings:** 🔴 %d critical · 🟠 %d warning · 🔵 %d suggestion\n",
				critical, warning, suggestion)
			if input.InlinePosted {
				b.WriteString("\nDetails are in the inline comments.\n")
			} else {
				b.WriteString("\nInline comments could not be posted, so the findings are listed here:\n\n")
				writeFindingsList(&b, input.Result.Findings, input.Language)
			}
		}
	}

	if input.Incremental {
		if bn {
			b.WriteString("\n_Incremental re-review: শুধু আগের review-এর পরের পরিবর্তন দেখা হয়েছে।_\n")
		} else {
			b.WriteString("\n_Incremental re-review: only changes since the last review were checked._\n")
		}
	}
	if input.FallbackFullReview {
		if bn {
			b.WriteString("\n_আগের reviewed commit পাওয়া যায়নি (force-push হতে পারে), তাই পুরো PR আবার review করা হয়েছে।_\n")
		} else {
			b.WriteString("\n_The previously reviewed commit was not reachable (possible force-push), so the full PR was reviewed again._\n")
		}
	}

	if input.Diff.Partial() || input.Diff.IgnoredCount > 0 || input.Diff.NoPatchCount > 0 {
		b.WriteString("\n<details>\n")
		if bn {
			b.WriteString("<summary>Review coverage</summary>\n\n")
		} else {
			b.WriteString("<summary>Review coverage</summary>\n\n")
		}
		if bn {
			fmt.Fprintf(&b, "- Review করা হয়েছে: %d file\n", len(input.Diff.Files))
		} else {
			fmt.Fprintf(&b, "- Reviewed: %d file(s)\n", len(input.Diff.Files))
		}
		if input.Diff.Partial() {
			names := input.Diff.SkippedNames
			shown := names
			if len(shown) > 20 {
				shown = shown[:20]
			}
			if bn {
				fmt.Fprintf(&b, "- Size cap-এর কারণে বাদ: %d file (%s%s)\n",
					len(names), strings.Join(shown, ", "), moreSuffix(len(names), len(shown)))
			} else {
				fmt.Fprintf(&b, "- Skipped by size caps: %d file(s) (%s%s)\n",
					len(names), strings.Join(shown, ", "), moreSuffix(len(names), len(shown)))
			}
		}
		if len(input.Diff.TruncatedFile) > 0 {
			if bn {
				fmt.Fprintf(&b, "- আংশিক দেখা হয়েছে (বড় diff): %s\n",
					strings.Join(input.Diff.TruncatedFile, ", "))
			} else {
				fmt.Fprintf(&b, "- Partially reviewed (large diff): %s\n",
					strings.Join(input.Diff.TruncatedFile, ", "))
			}
		}
		if input.Diff.IgnoredCount > 0 {
			if bn {
				fmt.Fprintf(&b, "- Ignore করা হয়েছে: %d file (lockfile/generated/binary/ignore path)\n",
					input.Diff.IgnoredCount)
			} else {
				fmt.Fprintf(&b, "- Ignored: %d file(s) (lockfiles, generated, binaries, ignore paths)\n",
					input.Diff.IgnoredCount)
			}
		}
		if input.Diff.NoPatchCount > 0 {
			if bn {
				fmt.Fprintf(&b, "- Patch পাওয়া যায়নি: %d file (binary বা খুব বড়)\n",
					input.Diff.NoPatchCount)
			} else {
				fmt.Fprintf(&b, "- No patch available: %d file(s) (binary or too large)\n",
					input.Diff.NoPatchCount)
			}
		}
		b.WriteString("\n</details>\n")
	}

	sha := input.HeadSHA
	if len(sha) > 7 {
		sha = sha[:7]
	}
	if bn {
		fmt.Fprintf(&b, "\n---\n<sub>Reviewed commit `%s` · plan: %s · [RexiO Niuna](https://niuna.rexio.pro) দিয়ে review করা হয়েছে — AI code review; approve, fix, আর merge শুধু repository-তে enable করা থাকলেই করে।</sub>\n",
			sha, input.Plan)
	} else {
		fmt.Fprintf(&b, "\n---\n<sub>Reviewed commit `%s` · plan: %s · Reviewed by [RexiO Niuna](https://niuna.rexio.pro) — AI code review; it approves, fixes, or merges only when the repository owner enables it.</sub>\n",
			sha, input.Plan)
	}
	return b.String()
}

func moreSuffix(total, shown int) string {
	if total > shown {
		return fmt.Sprintf(", and %d more", total-shown)
	}
	return ""
}

func writeFindingsList(b *strings.Builder, findings []Finding, language string) {
	for _, finding := range findings {
		fmt.Fprintf(b, "- **%s — %s** (`%s:%d`): %s\n",
			severityLabel(finding.Severity, language), finding.Title,
			finding.Path, finding.Line, finding.Body)
	}
}
