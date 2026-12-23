// Package version holds the build version, set at link time:
//
//	go build -ldflags "-X github.com/ansjdev/playline-tv/internal/version.Version=v1.0.0"
package version

// Version is "dev" for local builds and the git tag for releases.
var Version = "dev"
