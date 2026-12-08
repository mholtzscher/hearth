package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mholtzscher/hearth/internal/app/whatsapp"
)

func TestCommandPrecedenceAndYAMLOnlyDestination(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(
		path,
		[]byte(
			"adapter_id: yaml-id\nnats_url: nats://yaml:4222\nrecipient_id: user:yaml-creator\n"+
				"token_file: /secret\ndestination:\n  key: home\n  name: Household\n",
		),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HEARTH_ADAPTER_WHATSAPP_CONFIG", path)
	t.Setenv("HEARTH_ADAPTER_WHATSAPP_ADAPTER_ID", "env-id")
	t.Setenv("HEARTH_ADAPTER_WHATSAPP_NATS_URL", "nats://env:4222")
	var got whatsapp.Config
	var output bytes.Buffer
	command := newCommand(
		func(_ context.Context, config whatsapp.Config, _ *slog.Logger) error { got = config; return nil },
		&output,
	)
	if err := command.Run(t.Context(), []string{"hearth-adapter-whatsapp", "--adapter-id", "flag-id"}); err != nil {
		t.Fatal(err)
	}
	if got.AdapterID != "flag-id" || got.NATSURL != "nats://env:4222" ||
		got.RecipientID != "user:yaml-creator" || got.TokenFile != "/secret" ||
		got.Destination.Key != "home" || got.Destination.Name != "Household" {
		t.Fatalf("resolved=%+v", got)
	}
	if strings.Contains(output.String(), "/secret") || strings.Contains(output.String(), "user:yaml-creator") {
		t.Fatal("private configuration leaked")
	}
}

func TestTokenCredentialFailureUsesFixedDiagnostic(t *testing.T) {
	t.Parallel()
	malformed := filepath.Join(t.TempDir(), "malformed-token")
	if err := os.WriteFile(malformed, []byte("two words\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name string
		path string
	}{
		{"missing", filepath.Join(t.TempDir(), "missing-token")},
		{"not regular", t.TempDir()},
		{"malformed", malformed},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			assertTokenDiagnostic(t, test.path)
		})
	}
}

func assertTokenDiagnostic(t *testing.T, tokenPath string) {
	t.Helper()
	configPath := filepath.Join(t.TempDir(), "config.yaml")
	data := fmt.Sprintf(
		"adapter_id: whatsapp-main\nnats_url: nats://127.0.0.1:4222\n"+
			"recipient_id: user:test-creator\ntoken_file: %q\n"+
			"destination:\n  key: household\n  name: Household alerts\n",
		tokenPath,
	)
	if err := os.WriteFile(configPath, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	err := newCommand(whatsapp.Run, &output).Run(
		t.Context(),
		[]string{"hearth-adapter-whatsapp", "--config", configPath},
	)
	if !errors.Is(err, errAdapterFailed) {
		t.Fatalf("error=%v", err)
	}
	for _, expected := range []string{"error_code=token_unavailable", "stage=load_token"} {
		if !strings.Contains(output.String(), expected) {
			t.Fatalf("missing %q in %q", expected, output.String())
		}
	}
	for _, secret := range []string{tokenPath, configPath, "user:test-creator", "two words"} {
		if strings.Contains(output.String(), secret) {
			t.Fatalf("diagnostic leaked %q", secret)
		}
	}
}

func TestMalformedExplicitConfigFailsEvenWithOverrides(t *testing.T) {
	t.Parallel()
	for _, source := range []string{
		"adapter_id: [",
		"adapter_id: one\nadapter_id: two\n",
		"adapter_id: one\n---\nadapter_id: two\n",
	} {
		path := filepath.Join(t.TempDir(), "config.yaml")
		if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
			t.Fatal(err)
		}
		called := false
		command := newCommand(
			func(context.Context, whatsapp.Config, *slog.Logger) error { called = true; return nil },
			&bytes.Buffer{},
		)
		if err := command.Run(
			t.Context(),
			[]string{"hearth-adapter-whatsapp", "--config", path, "--adapter-id", "flag-id"},
		); err == nil || called {
			t.Fatalf("malformed config reached assembly: %v", err)
		}
	}
}
