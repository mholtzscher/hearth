package telemetry

// Version is the Hearth release this build belongs to. Adapters and the
// simulator report it when they register a Session, and every process reports
// it as the telemetry service.version. Release-please rewrites only the line
// that carries the x-release-please-version marker, so keep the marker there.
const Version = "0.39.0" // x-release-please-version
