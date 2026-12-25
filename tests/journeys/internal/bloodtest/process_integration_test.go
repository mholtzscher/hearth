//go:build integration

package bloodtest_test

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/tests/journeys/internal/bloodtest"
)

func TestProcessConfigExit(t *testing.T) {
	t.Parallel()
	p := bloodtest.NewProvider(t, "dataservice.accuweather.com", http.NotFoundHandler())
	binary := filepath.Join(t.TempDir(), "adapter")
	const script = `#!/bin/sh
[ "$1" = --config ] && [ -r "$SSL_CERT_FILE" ] && [ -z "$HOME$NO_PROXY" ] || exit 2
read -r config < "$2"
echo "$config $HTTPS_PROXY $HEARTH_ACCUWEATHER_API_KEY" >&2
exit 1
`
	if err := os.WriteFile(binary, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	proc := bloodtest.Start(t, binary, p, "invalid\n", map[string]string{"HEARTH_ACCUWEATHER_API_KEY": "synthetic"})
	output, err := proc.Wait(t)
	if err == nil || strings.TrimSpace(output) != "invalid "+p.ProxyURL+" [redacted]" {
		t.Fatalf("unexpected exit: %v, output %q", err, output)
	}
}

// TestProcessStop waits for the signal handler before asking the child to exit.
func TestProcessStop(t *testing.T) {
	t.Parallel()
	p := bloodtest.NewProvider(t, "api.whatsapp.com", http.NotFoundHandler())
	p.Close()
	dialer := &net.Dialer{Timeout: time.Second}
	conn, err := dialer.DialContext(t.Context(), "tcp", strings.TrimPrefix(p.ProxyURL, "http://"))
	if err == nil {
		_ = conn.Close()
		t.Fatal("proxy listener still open")
	}
	dir := t.TempDir()
	binary := filepath.Join(dir, "adapter")
	const script = `#!/bin/sh
trap 'echo stopped; exit 0' TERM
echo "ready $WHATSAPP_AGENT_TOKEN" >&2
while :; do /bin/sleep 0.05; done
`
	if err = os.WriteFile(binary, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	proc := bloodtest.Start(t, binary, p, "{}", map[string]string{"WHATSAPP_AGENT_TOKEN": "synthetic"})
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	if !proc.WaitForOutput(ctx, func(output string) bool { return output == "ready [redacted]\n" }) {
		t.Fatal("waiting for redacted adapter readiness")
	}
	proc.Stop(t)
	if output, exitErr := proc.Wait(t); output != "ready [redacted]\nstopped\n" || exitErr != nil {
		t.Fatalf("shutdown: %q, %v", output, exitErr)
	}
}

func TestBrokerProcessIsolatesEnvironment(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "adapter")
	const script = `#!/bin/sh
[ "$1" = --config ] && [ -z "${HTTPS_PROXY+x}${SSL_CERT_FILE+x}${WHATSAPP_AGENT_TOKEN+x}" ] || exit 2
read -r config < "$2"
echo "$config"
`
	if err := os.WriteFile(binary, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HEARTH_BLOOD_ECOWITT", binary)
	t.Setenv("WHATSAPP_AGENT_TOKEN", "synthetic")
	path := bloodtest.Binary(t, "HEARTH_BLOOD_ECOWITT")
	proc := bloodtest.StartBrokerOnly(t, path, "broker\n")
	if output, err := proc.Wait(t); err != nil || output != "broker\n" {
		t.Fatalf("broker-only launch: %v, output %q", err, output)
	}
}
