//go:build integration

package discord_test

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	natsgo "github.com/nats-io/nats.go"

	"github.com/mholtzscher/hearth/internal/platform/nats/natstest"
	"github.com/mholtzscher/hearth/tests/journeys/internal/bloodtest"
)

const discordWireSubject = "hearth.v1.adapter.discord-blood"

func TestBloodDiscordInvalidStartup(t *testing.T) {
	t.Parallel()
	binary := bloodtest.Binary(t, "HEARTH_BLOOD_DISCORD")
	for _, tc := range []struct{ name, extra, secret string }{
		{"invalid_yaml", "broken: [\n", integrationWebhook},
		{"invalid_secret", "", integrationWebhook + "?thread_id=42"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			core, requests := discordWireBroker(t)
			provider := bloodtest.NewProvider(t, "discord.com", http.NotFoundHandler())
			process := startDiscordWire(t, binary, core.ConnectedUrl(), provider, tc.secret, tc.extra, nil)
			expectDiscordExit(t, process)
			if err := core.FlushTimeout(time.Second); err != nil {
				t.Fatal(err)
			}
			if count, _, err := requests.Pending(); err != nil || count != 0 {
				t.Fatalf("invalid startup published %d adapter requests: %v", count, err)
			}
			if accepted, rejected := provider.Connections(); accepted != 0 || rejected != 0 {
				t.Fatal("invalid startup contacted the provider")
			}
		})
	}
}

func discordWireBroker(t *testing.T) (*natsgo.Conn, *natsgo.Subscription) {
	t.Helper()
	broker := natstest.StartPlainServer(t)
	core, err := natsgo.Connect(broker.ClientURL(), natsgo.NoEcho())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(core.Close)
	requests, err := core.SubscribeSync("hearth.v1.adapter.>")
	if err != nil {
		t.Fatal(err)
	}
	if err = core.FlushTimeout(time.Second); err != nil {
		t.Fatal(err)
	}
	return core, requests
}

func startDiscordWire(
	t *testing.T, binary, broker string, provider *bloodtest.Provider, secret, extra string,
	env map[string]string,
) *bloodtest.Process {
	t.Helper()
	path := filepath.Join(t.TempDir(), "private-discord-hook")
	if err := os.WriteFile(path, []byte(secret+"\n"), 0o600); err != nil {
		t.Fatal("could not write synthetic webhook")
	}
	config := fmt.Sprintf(`adapter_id: discord-blood
nats_url: %s
destinations:
  household:
    name: Household alerts
    webhook_url_file: %s
%s`, broker, path, extra)
	return bloodtest.StartRedacted(t, binary, provider, config, env, path, "not-real-credential")
}

func expectDiscordExit(t *testing.T, process *bloodtest.Process) {
	t.Helper()
	output, err := process.Wait(t)
	var exit *exec.ExitError
	if !errors.As(err, &exit) || !exit.Exited() {
		t.Fatalf("expected nonzero adapter exit, got %v", err)
	}
	for _, private := range []string{"[redacted]", "private-discord-hook", "/api/webhooks/", "config.yaml"} {
		if strings.Contains(output, private) {
			t.Fatal("adapter diagnostic exposed private configuration")
		}
	}
}
