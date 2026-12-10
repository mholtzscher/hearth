package telemetry

import (
	"runtime/debug"
)

// unknownVersion is reported when the binary carries no module version or VCS
// stamp, such as a test binary.
const unknownVersion = "unknown"

// revisionLength is how many hex digits of the VCS revision a version keeps.
const revisionLength = 12

// serviceVersion identifies the running build: the module version for a
// tagged build, otherwise the 12-character VCS revision with a "-dirty"
// suffix for a modified tree. OTEL_RESOURCE_ATTRIBUTES=service.version=…
// overrides it, for example with the release tag a deployment pins.
func serviceVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return unknownVersion
	}
	if version := info.Main.Version; version != "" && version != "(devel)" {
		return version
	}
	var revision, modified string
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			revision = setting.Value
		case "vcs.modified":
			modified = setting.Value
		}
	}
	if revision == "" {
		return unknownVersion
	}
	if len(revision) > revisionLength {
		revision = revision[:revisionLength]
	}
	if modified == "true" {
		revision += "-dirty"
	}
	return revision
}
