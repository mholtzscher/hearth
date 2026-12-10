package whatsapp_test

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mholtzscher/hearth/adapters/whatsapp/app"
)

func validConfig() whatsapp.Config {
	return whatsapp.Config{
		AdapterID:   "whatsapp-main",
		NATSURL:     "nats://127.0.0.1:4222",
		RecipientID: "user:test-creator",
		TokenFile:   "/run/secrets/whatsapp-agent-token",
		Destination: whatsapp.DestinationConfig{
			Key:  "household",
			Name: "Household alerts",
		},
	}
}

func TestTokenCredentialFailuresAreClassified(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	malformed := filepath.Join(t.TempDir(), "malformed-token")
	if err := os.WriteFile(malformed, []byte("two words\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	oversized := filepath.Join(t.TempDir(), "oversized-token")
	if err := os.WriteFile(oversized, []byte(strings.Repeat("x", 4097)), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name string
		path string
	}{
		{"missing", filepath.Join(t.TempDir(), "missing-token")},
		{"not regular", directory},
		{"malformed", malformed},
		{"oversized", oversized},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			config := validConfig()
			config.TokenFile = test.path
			err := whatsapp.Run(t.Context(), config, slog.New(slog.DiscardHandler))
			if !errors.Is(err, whatsapp.ErrTokenUnavailable) {
				t.Fatalf("classification=%v", err)
			}
			for _, secret := range []string{test.path, "two words", strings.Repeat("x", 4097)} {
				if strings.Contains(err.Error(), secret) {
					t.Fatal("credential failure leaked input")
				}
			}
		})
	}
}

func TestConfigValidation(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name   string
		mutate func(*whatsapp.Config)
		valid  bool
	}{
		{"valid", func(*whatsapp.Config) {}, true},
		{"adapter slug", func(config *whatsapp.Config) { config.AdapterID = "WhatsApp Main" }, false},
		{"nats url", func(config *whatsapp.Config) { config.NATSURL = "http://127.0.0.1:4222" }, false},
		{"blank recipient", func(config *whatsapp.Config) { config.RecipientID = "" }, false},
		{"phone recipient", func(config *whatsapp.Config) { config.RecipientID = "15551234567" }, false},
		{"agent recipient", func(config *whatsapp.Config) { config.RecipientID = "agent:123" }, false},
		{"recipient whitespace", func(config *whatsapp.Config) { config.RecipientID = "user:test creator" }, false},
		{"environment token mode", func(config *whatsapp.Config) { config.TokenFile = "" }, true},
		{"blank token file", func(config *whatsapp.Config) { config.TokenFile = " " }, false},
		{"destination key", func(config *whatsapp.Config) { config.Destination.Key = "Household alerts" }, false},
		{"blank name", func(config *whatsapp.Config) { config.Destination.Name = " \n" }, false},
		{"maximum name", func(config *whatsapp.Config) { config.Destination.Name = strings.Repeat("a", 200) }, true},
		{"overlong name", func(config *whatsapp.Config) { config.Destination.Name = strings.Repeat("a", 201) }, false},
		{"invalid name utf8", func(config *whatsapp.Config) { config.Destination.Name = "\xff" }, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			config := validConfig()
			test.mutate(&config)
			if err := config.Validate(); (err == nil) != test.valid {
				t.Fatalf("valid=%t err=%v", test.valid, err)
			}
		})
	}
}

func TestEnvironmentTokenSource(t *testing.T) {
	for _, value := range []string{"", "bad token", "padded\n", strings.Repeat("x", 4097)} {
		t.Setenv("WHATSAPP_AGENT_TOKEN", value)
		if _, err := whatsapp.ReadToken(""); !errors.Is(err, whatsapp.ErrTokenUnavailable) {
			t.Fatal("expected safe credential failure")
		}
	}
	t.Setenv("WHATSAPP_AGENT_TOKEN", "env-fixture")
	if got, err := whatsapp.ReadToken(""); err != nil || got != "env-fixture" {
		t.Fatal("omitted token_file did not select environment token")
	}
	path := filepath.Join(t.TempDir(), "token")
	if _, err := whatsapp.ReadToken(path); !errors.Is(err, whatsapp.ErrTokenUnavailable) {
		t.Fatal("missing explicit file fell back to environment")
	}
	if err := os.WriteFile(path, []byte("file-fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := whatsapp.ReadToken(path); err != nil || got != "file-fixture" {
		t.Fatal("explicit file did not select file token")
	}
}
