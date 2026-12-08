package main

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mholtzscher/hearth/adapters/homekit/app"
)

func TestNewApplicationLoggerLevelThresholds(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		level     string
		wantDebug bool
		wantInfo  bool
		wantWarn  bool
		wantError bool
	}{
		{name: "zero value selects info", level: "", wantInfo: true, wantWarn: true, wantError: true},
		{name: "debug", level: "debug", wantDebug: true, wantInfo: true, wantWarn: true, wantError: true},
		{name: "info", level: "info", wantInfo: true, wantWarn: true, wantError: true},
		{name: "warn", level: "warn", wantWarn: true, wantError: true},
		{name: "error", level: "error", wantError: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			logger, err := newApplicationLogger(&bytes.Buffer{}, logOptions{Level: test.level})
			require.NoError(t, err)
			ctx := context.Background()
			assert.Equal(t, test.wantDebug, logger.Enabled(ctx, slog.LevelDebug))
			assert.Equal(t, test.wantInfo, logger.Enabled(ctx, slog.LevelInfo))
			assert.Equal(t, test.wantWarn, logger.Enabled(ctx, slog.LevelWarn))
			assert.Equal(t, test.wantError, logger.Enabled(ctx, slog.LevelError))
		})
	}
}

func TestNewApplicationLoggerFormatsAndRecordIdentity(t *testing.T) {
	t.Parallel()
	for _, format := range []string{"", "text", "json"} {
		t.Run("format="+format, func(t *testing.T) {
			t.Parallel()
			var output bytes.Buffer
			logger, err := newApplicationLogger(&output, logOptions{Format: format})
			require.NoError(t, err)
			logger.Info("started")
			line := strings.TrimSpace(output.String())
			if format == "json" {
				var record map[string]any
				require.NoError(t, json.Unmarshal([]byte(line), &record))
				assert.Equal(t, homekit.SoftwareName, record["app"])
				pid, ok := record["pid"].(float64)
				require.True(t, ok)
				assert.Equal(t, os.Getpid(), int(pid))
				assert.Equal(t, 1, strings.Count(line, `"app":`))
				assert.Equal(t, 1, strings.Count(line, `"pid":`))
				return
			}
			assert.False(t, strings.HasPrefix(line, "{"))
			assert.Contains(t, line, "app="+homekit.SoftwareName)
			assert.Equal(t, 1, strings.Count(line, "app="))
			assert.Equal(t, 1, strings.Count(line, "pid="))
		})
	}
}

func TestNewApplicationLoggerRejectsInvalidOptionsSafely(t *testing.T) {
	t.Parallel()
	sentinel := "tok-secret-" + strings.Repeat("x", 8)
	tests := []struct {
		name    string
		options logOptions
		allowed string
	}{
		{name: "level", options: logOptions{Level: sentinel}, allowed: "debug, info, warn, error"},
		{name: "format", options: logOptions{Format: sentinel}, allowed: "text, json"},
		{name: "uppercase level", options: logOptions{Level: "INFO"}, allowed: "debug, info, warn, error"},
		{name: "uppercase format", options: logOptions{Format: "JSON"}, allowed: "text, json"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			logger, err := newApplicationLogger(&bytes.Buffer{}, test.options)
			require.Error(t, err)
			assert.Nil(t, logger)
			assert.NotContains(t, err.Error(), sentinel)
			assert.Contains(t, err.Error(), test.allowed)
		})
	}
}

func TestNewApplicationLoggerRequiresOutput(t *testing.T) {
	t.Parallel()
	logger, err := newApplicationLogger(nil, logOptions{})
	require.Error(t, err)
	assert.Nil(t, logger)
}

func TestNewApplicationLoggerLeavesGlobalDefault(t *testing.T) {
	t.Parallel()
	before := slog.Default()
	_, err := newApplicationLogger(&bytes.Buffer{}, logOptions{})
	require.NoError(t, err)
	assert.Equal(t, before, slog.Default())
}
