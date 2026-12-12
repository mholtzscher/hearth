//go:build integration

package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/mholtzscher/hearth/internal/process/cmdtest"
)

func TestMainCLI(t *testing.T) {
	t.Parallel()
	binary := cmdtest.Build(t, ".")

	t.Run("LoggingFlagsAndConfigFailure", func(t *testing.T) {
		t.Parallel()
		checkLoggingFlagsAndConfigFailure(t, binary)
	})
	t.Run("HelpDoesNotLoadConfiguration", func(t *testing.T) {
		t.Parallel()
		checkHelpDoesNotLoadConfiguration(t, binary)
	})
	t.Run("TypedFlagErrorsPrecedeStructuredLogging", func(t *testing.T) {
		t.Parallel()
		checkTypedFlagErrorsPrecedeStructuredLogging(t, binary)
	})
	t.Run("InvalidLoggingOptionPrintedOnce", func(t *testing.T) {
		t.Parallel()
		checkInvalidLoggingOptionPrintedOnce(t, binary)
	})
}

// This test protects executable bootstrap and fails if invalid logging flags
// do not fail fast before configuration load, echo the rejected value, or
// misreport the configuration failure in either format.
func checkLoggingFlagsAndConfigFailure(t *testing.T, binary string) {
	t.Run("invalid flags", func(t *testing.T) {
		t.Parallel()
		cmdtest.CheckInvalidLogFlags(t, binary)
	})
	t.Run("missing config text", func(t *testing.T) {
		t.Parallel()
		cmdtest.CheckMissingConfigText(t, binary)
	})
	t.Run("missing config json", func(t *testing.T) {
		t.Parallel()
		cmdtest.CheckMissingConfigJSON(t, binary, "hearthd")
	})
	t.Run("invalid config detail", func(t *testing.T) {
		t.Parallel()
		cmdtest.CheckInvalidConfigDetail(t, binary, "hearthd",
			"household_timezone: UTC\n"+
				"http_addr: not-a-host-port\n")
	})
	t.Run("startup cancellation", func(t *testing.T) {
		t.Parallel()
		natsURL := cmdtest.StartProcessNATS(t)
		configYAML :=
			"http_addr: \"127.0.0.1:" + cmdtest.FreeLoopbackPort(t) + "\"\n" +
				"nats_url: \"" + natsURL + "\"\n" +
				"household_timezone: UTC\nsqlite_path: \"" + filepath.Join(t.TempDir(), "hearth.db") + "\"\n"
		cmdtest.CheckStartupCancellation(t, binary, configYAML, "hearthd")
	})
}

// checkHelpDoesNotLoadConfiguration protects the standard help path; it
// fails if startup or config-file validation runs before help is rendered.
func checkHelpDoesNotLoadConfiguration(t *testing.T, binary string) {
	result := cmdtest.Run(t, binary, "--help")
	if result.ExitCode != 0 {
		t.Fatalf("help exited %d: %s", result.ExitCode, result.Stderr)
	}
	if !strings.Contains(result.Stdout+result.Stderr, "run Hearth Core") {
		t.Fatalf("help output did not describe hearthd: stdout=%q stderr=%q", result.Stdout, result.Stderr)
	}
}

// checkTypedFlagErrorsPrecedeStructuredLogging protects urfave's typed
// flag parsing: malformed CLI durations must stop before the application
// logger starts or configuration is loaded.
func checkTypedFlagErrorsPrecedeStructuredLogging(t *testing.T, binary string) {
	result := cmdtest.Run(t, binary, "--observation-retention", "not-a-duration")
	if result.ExitCode == 0 {
		t.Fatalf("malformed duration exited 0: %q", result.Stderr)
	}
	if !strings.Contains(result.Stderr, "duration") {
		t.Fatalf("typed flag diagnostic missing: %q", result.Stderr)
	}
	if strings.Contains(result.Stderr, "process.starting") || strings.Contains(result.Stderr, "load_config") {
		t.Fatalf("typed flag error reached application logging: %q", result.Stderr)
	}
}

func checkInvalidLoggingOptionPrintedOnce(t *testing.T, binary string) {
	for _, tt := range []struct {
		name, flag, value, diagnostic string
	}{
		{"level", "--log-level", "invalid", "logging: invalid log level"},
		{"format", "--log-format", "invalid", "logging: invalid log format"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result := cmdtest.Run(t, binary, tt.flag, tt.value)
			if result.ExitCode == 0 || strings.Count(result.Stderr, tt.diagnostic) != 1 {
				t.Fatalf("logging error should appear once, exit=%d stderr=%q", result.ExitCode, result.Stderr)
			}
		})
	}
}
