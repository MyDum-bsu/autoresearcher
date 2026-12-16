// Package version reports the release and build identity of Autoresearcher.
package version

import (
	_ "embed"
	"runtime/debug"
	"strings"
)

// go:embed cannot reach above this package. After changing the root VERSION,
// run go generate ./internal/version and commit the copy with the release.
//
//go:generate cp ../../VERSION version.txt
//go:embed version.txt
var embeddedVersion string

// BaseVersion returns the PEP 440 version without build metadata.
func BaseVersion() string {
	return strings.TrimSuffix(embeddedVersion, "\n")
}

// DisplayVersion includes the VCS revision and dirty marker when stamped by Go.
func DisplayVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return BaseVersion()
	}
	return formatVersion(info.Settings)
}

func formatVersion(settings []debug.BuildSetting) string {
	var revision string
	var dirty bool
	for _, setting := range settings {
		switch setting.Key {
		case "vcs.revision":
			revision = setting.Value
		case "vcs.modified":
			dirty = setting.Value == "true"
		}
	}
	if revision == "" {
		return BaseVersion()
	}
	if dirty {
		revision += "-dirty"
	}
	return BaseVersion() + " (" + revision + ")"
}
