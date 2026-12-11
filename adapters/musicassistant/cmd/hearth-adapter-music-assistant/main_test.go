package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mholtzscher/hearth/adapters/musicassistant/app"
)

func writeConfig(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "music-assistant.yaml")
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// This test protects the executable lifecycle: one Run call sits between
// process.starting, process.config_loaded and process.stopped, with no
// process.failed record.
func TestCommandLogsLifecycle(t *testing.T) {
	t.Parallel()
	path := writeConfig(t, "adapter_id: music-assistant\nnats_url: nats://127.0.0.1:4222\n"+
		"server_url: http://127.0.0.1:8095\ntoken_file: /run/secrets/music_assistant_token\n")
	var logs bytes.Buffer
	called := false
	cmd := command(
		func(_ context.Context, config musicassistant.Config, _ *slog.Logger) error {
			called = true
			if config.AdapterID != "music-assistant" {
				t.Fatalf("adapter id = %q, want music-assistant", config.AdapterID)
			}
			return nil
		},
		&logs,
	)
	if err := cmd.Run(t.Context(), []string{executable, "--config", path, "--log-format", "json"}); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	record := logs.String()
	if !called {
		t.Fatalf("run was not called; logs = %s", record)
	}
	for _, event := range []string{"process.starting", "process.config_loaded", "process.stopped"} {
		if !strings.Contains(record, `"event":"`+event+`"`) {
			t.Fatalf("logs = %s, want %s", record, event)
		}
	}
	if strings.Contains(record, `"event":"process.failed"`) {
		t.Fatalf("logs = %s, want no process.failed", record)
	}
}

// This test protects the configuration failure boundary: an unreadable
// configuration reports one process.failed with the fixed stage and code,
// returns the executable's failure error, and never starts Run.
func TestCommandConfigFailure(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	called := false
	cmd := command(
		func(context.Context, musicassistant.Config, *slog.Logger) error { called = true; return nil },
		&logs,
	)
	err := cmd.Run(t.Context(), []string{
		executable, "--config", filepath.Join(t.TempDir(), "missing.yaml"), "--log-format", "json",
	})
	if !errors.Is(err, errAdapterFailed) {
		t.Fatalf("Run() error = %v, want errAdapterFailed", err)
	}
	if called {
		t.Fatal("run was called after a configuration failure")
	}
	record := logs.String()
	if !strings.Contains(record, `"event":"process.starting"`) ||
		strings.Contains(record, `"event":"process.config_loaded"`) {
		t.Fatalf("logs = %s, want starting without config_loaded", record)
	}
	for _, want := range []string{
		`"level":"ERROR"`,
		`"event":"process.failed"`,
		`"stage":"load_config"`,
		`"error_code":"config_invalid"`,
	} {
		if !strings.Contains(record, want) {
			t.Fatalf("logs = %s, want %s", record, want)
		}
	}
}
