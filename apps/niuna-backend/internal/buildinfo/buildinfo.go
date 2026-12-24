// Package buildinfo holds version metadata injected at build time via
// -ldflags -X (see Dockerfile and .github/workflows/backend-image.yml).
package buildinfo

// Version is the release version or image tag; "dev" for local builds.
var Version = "dev"

// Commit is the git commit SHA the binary was built from.
var Commit = "unknown"
