//go:build integration

package bloodtest_test

import (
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
: > "$0.ready"
while :; do /bin/sleep 0.05; done
`
	if err = os.WriteFile(binary, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	proc := bloodtest.Start(t, binary, p, "{}", nil)
	deadline := time.After(3 * time.Second)
	for {
		if _, err = os.Stat(binary + ".ready"); err == nil {
			break
		}
		select {
		case <-deadline:
			t.Fatal("waiting for adapter readiness")
		case <-time.After(10 * time.Millisecond):
		}
	}
	proc.Stop(t)
	if output, exitErr := proc.Wait(t); output != "stopped\n" || exitErr != nil {
		t.Fatalf("shutdown: %q, %v", output, exitErr)
	}
}
