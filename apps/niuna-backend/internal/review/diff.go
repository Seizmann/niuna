// Package review is the Niuna review engine (roadmap step 5): it turns
// auto_review / incremental_review jobs into one summary comment plus
// severity-tagged inline comments, with a check run reporting status.
//
// METADATA ONLY: diffs, PR text, rules files, and model output live in
// memory for the duration of one job. The database keeps SHAs, status,
// the summary comment ID, and usage counts — never code or comment
// bodies (REQUIREMENT.md section 7, DECISION).
package review

import (
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/githubapp"
)

// Review caps. A review sends at most MaxFiles files and MaxDiffChars of
// patch text to the LLM; anything beyond is disclosed as skipped in the
// summary (large-PR partial review, REQUIREMENT.md section 4 DECISION).
const (
	MaxFiles        = 40
	MaxDiffChars    = 120_000
	MaxFileChars    = 20_000
	MaxRulesChars   = 8_000 // per rules file
	MaxInline       = 10
	MaxSummaryChars = 4_000
)

// RulesFiles are read from the PR head when present, in this order
// (REQUIREMENT.md section 4 DEFAULT), each capped at MaxRulesChars.
var RulesFiles = []string{
	"AGENTS.md",
	"CONTRIBUTING.md",
	".github/muse-instructions.md",
}

// lockfiles and generated artifacts ignored by default (section 4).
var ignoredBasenames = map[string]bool{
	"package-lock.json": true, "yarn.lock": true, "pnpm-lock.yaml": true,
	"bun.lockb": true, "Cargo.lock": true, "go.sum": true,
	"composer.lock": true, "Gemfile.lock": true, "poetry.lock": true,
	"uv.lock": true, "flake.lock": true, "Pipfile.lock": true,
	"mix.lock": true, "pubspec.lock": true, "packages.lock.json": true,
}

var ignoredExtensions = map[string]bool{
	// images and media
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true,
	".ico": true, ".bmp": true, ".tiff": true, ".mp3": true, ".mp4": true,
	".mov": true, ".wav": true, ".ogg": true, ".webm": true,
	// binaries and archives
	".exe": true, ".dll": true, ".so": true, ".dylib": true, ".bin": true,
	".zip": true, ".tar": true, ".gz": true, ".xz": true, ".7z": true,
	".rar": true, ".pdf": true, ".woff": true, ".woff2": true,
	".ttf": true, ".otf": true, ".eot": true, ".class": true,
	".jar": true, ".wasm": true, ".pyc": true, ".o": true, ".a": true,
	// minified / source maps
	".map": true, ".min.js": true, ".min.css": true,
}

var ignoredDirSegments = map[string]bool{
	"vendor": true, "node_modules": true, "third_party": true,
	".git": true, "dist": true, "build": true, "target": true,
	"__pycache__": true, ".next": true, "coverage": true,
}

var generatedSuffixes = []string{
	".pb.go", "_generated.go", ".generated.ts", ".generated.js",
	"_pb2.py", ".designer.cs", ".g.dart", ".freezed.dart",
}

// isIgnoredByDefault reports whether a path is a lockfile, generated
// code, binary/image, or vendored dependency (REQUIREMENT.md section 4).
func isIgnoredByDefault(filename string) bool {
	base := path.Base(filename)
	if ignoredBasenames[base] {
		return true
	}
	lower := strings.ToLower(filename)
	for _, suffix := range generatedSuffixes {
		if strings.HasSuffix(lower, suffix) {
			return true
		}
	}
	if ignoredExtensions[strings.ToLower(path.Ext(filename))] {
		return true
	}
	for _, segment := range strings.Split(filename, "/") {
		if ignoredDirSegments[segment] {
			return true
		}
	}
	return false
}

// matchesIgnorePath checks one dashboard ignore pattern: exact path,
// directory prefix ("docs/"), or glob ("*.snap", "src/*.gen.go") matched
// against the full path and the basename.
func matchesIgnorePath(pattern, filename string) bool {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return false
	}
	if pattern == filename {
		return true
	}
	if strings.HasSuffix(pattern, "/") && strings.HasPrefix(filename, pattern) {
		return true
	}
	if ok, _ := path.Match(pattern, filename); ok {
		return true
	}
	if ok, _ := path.Match(pattern, path.Base(filename)); ok {
		return true
	}
	return false
}

func isIgnored(filename string, ignorePaths []string) bool {
	if isIgnoredByDefault(filename) {
		return true
	}
	for _, pattern := range ignorePaths {
		if matchesIgnorePath(pattern, filename) {
			return true
		}
	}
	return false
}

// fileCategory ranks review importance: source, tests, config, docs
// (REQUIREMENT.md section 4 DEFAULT order).
func fileCategory(filename string) int {
	lower := strings.ToLower(filename)
	base := path.Base(lower)
	ext := path.Ext(lower)
	switch {
	case isTestFile(lower, base):
		return 1
	case isDocFile(lower, base, ext):
		return 3
	case isConfigFile(lower, base, ext):
		return 2
	default:
		return 0
	}
}

func isTestFile(lower, base string) bool {
	if strings.Contains(lower, "/test") || strings.HasPrefix(lower, "test") ||
		strings.Contains(lower, "__tests__/") || strings.Contains(lower, "/spec/") {
		return true
	}
	for _, marker := range []string{"_test.", ".test.", ".spec.", "_spec."} {
		if strings.Contains(base, marker) {
			return true
		}
	}
	return strings.HasPrefix(base, "test_")
}

func isDocFile(lower, base, ext string) bool {
	switch ext {
	case ".md", ".mdx", ".rst", ".txt", ".adoc":
		return true
	}
	return strings.HasPrefix(lower, "docs/") || base == "license" ||
		strings.HasPrefix(base, "readme")
}

func isConfigFile(lower, base, ext string) bool {
	switch ext {
	case ".json", ".yaml", ".yml", ".toml", ".ini", ".cfg", ".env",
		".xml", ".properties", ".gradle", ".tf", ".hcl":
		return true
	}
	switch base {
	case "dockerfile", "makefile", ".gitignore", ".dockerignore",
		".editorconfig", "go.mod", "package.json", "cargo.toml":
		return true
	}
	return strings.HasPrefix(lower, ".github/")
}

// PreparedDiff is the capped, ordered file set sent to the LLM plus the
// disclosure of what was left out.
type PreparedDiff struct {
	Files         []githubapp.PRFile // reviewed, importance order, patches capped
	SkippedNames  []string           // reviewable files dropped by caps
	IgnoredCount  int                // lockfiles/generated/binary/ignore-paths
	NoPatchCount  int                // files GitHub gave no patch for (binary/too large)
	TruncatedFile []string           // files whose patch was truncated to fit
}

// Partial reports whether caps dropped reviewable files.
func (p PreparedDiff) Partial() bool { return len(p.SkippedNames) > 0 }

// PrepareDiff filters ignored files, orders by importance (source,
// tests, config, docs; then largest change first), and applies the file
// and character caps. Removed files and patch-less files are counted,
// not reviewed.
func PrepareDiff(files []githubapp.PRFile, ignorePaths []string) PreparedDiff {
	var prepared PreparedDiff
	var candidates []githubapp.PRFile
	for _, file := range files {
		switch {
		case file.Status == "removed":
			prepared.IgnoredCount++
		case isIgnored(file.Filename, ignorePaths):
			prepared.IgnoredCount++
		case strings.TrimSpace(file.Patch) == "":
			prepared.NoPatchCount++
		default:
			candidates = append(candidates, file)
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		ci, cj := fileCategory(candidates[i].Filename), fileCategory(candidates[j].Filename)
		if ci != cj {
			return ci < cj
		}
		return candidates[i].Changes > candidates[j].Changes
	})

	total := 0
	for _, file := range candidates {
		if len(prepared.Files) >= MaxFiles || total >= MaxDiffChars {
			prepared.SkippedNames = append(prepared.SkippedNames, file.Filename)
			continue
		}
		patch := file.Patch
		if len(patch) > MaxFileChars {
			patch = patch[:MaxFileChars]
			prepared.TruncatedFile = append(prepared.TruncatedFile, file.Filename)
		}
		if total+len(patch) > MaxDiffChars {
			remaining := MaxDiffChars - total
			if remaining < 500 {
				prepared.SkippedNames = append(prepared.SkippedNames, file.Filename)
				continue
			}
			patch = patch[:remaining]
			prepared.TruncatedFile = append(prepared.TruncatedFile, file.Filename)
		}
		file.Patch = patch
		total += len(patch)
		prepared.Files = append(prepared.Files, file)
	}
	return prepared
}

// DiffLines returns the set of new-side line numbers that appear in a
// file's patch hunks (added and context lines). Inline comments may only
// anchor to these lines; GitHub rejects anything else with 422.
func DiffLines(patch string) map[int]bool {
	lines := map[int]bool{}
	newLine := 0
	inHunk := false
	for _, raw := range strings.Split(patch, "\n") {
		if strings.HasPrefix(raw, "@@") {
			start, ok := parseHunkNewStart(raw)
			if ok {
				newLine = start
				inHunk = true
			}
			continue
		}
		if !inHunk || raw == "" {
			continue
		}
		switch raw[0] {
		case '+':
			lines[newLine] = true
			newLine++
		case ' ':
			lines[newLine] = true
			newLine++
		case '-':
			// Old-side only; new-side counter does not move.
		case '\\':
			// "\ No newline at end of file"
		default:
			// Unexpected line (e.g. truncated patch): stop trusting
			// line numbers beyond this point.
			inHunk = false
		}
	}
	return lines
}

// parseHunkNewStart extracts the new-side start line from a hunk header
// like "@@ -10,5 +12,7 @@ func main()".
func parseHunkNewStart(header string) (int, bool) {
	plus := strings.Index(header, "+")
	if plus < 0 {
		return 0, false
	}
	rest := header[plus+1:]
	end := strings.IndexAny(rest, ", @")
	if end < 0 {
		return 0, false
	}
	start, err := strconv.Atoi(rest[:end])
	if err != nil || start < 1 {
		return 0, false
	}
	return start, true
}
