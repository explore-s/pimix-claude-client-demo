// Package version exposes build-time metadata injected via ldflags.
package version

import "fmt"

// Build-time vars. Set via:
//   go build -ldflags "-X 'github.com/pimix-hk/pimix-claude-client/internal/version.Version=v0.1.0' ..."
var (
	Version   = "v0.0.0-dev"
	BuildTime = "unknown"
	GitCommit = "unknown"
)

// Full returns "pimix vX.Y.Z (BUILD_TIME, GIT_COMMIT)".
func Full() string {
	return fmt.Sprintf("pimix %s (%s, %s)", Version, BuildTime, GitCommit)
}
