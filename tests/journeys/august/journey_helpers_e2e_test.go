//go:build e2e

package august_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	augustapp "github.com/mholtzscher/hearth/adapters/august/app"
	"github.com/mholtzscher/hearth/internal/app/hearthd"
	"github.com/mholtzscher/hearth/internal/platform/db/dbtest"
	"github.com/mholtzscher/hearth/tests/journeys/coreharness"
)

// journeyTransport sends the vendor calls to the synthetic provider and keeps
// Core's loopback traffic on the process transport. Anything else is refused so
// a mistaken destination cannot reach an external service.
type journeyTransport struct {
	previous http.RoundTripper
	provider http.RoundTripper
}

func (t journeyTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	switch r.URL.Hostname() {
	case "127.0.0.1", "localhost", "::1":
		return t.previous.RoundTrip(r)
	}
	if r.URL.Scheme != "https" || r.URL.Host != "api-production.august.com" {
		return nil, fmt.Errorf("journey blocked external request to %s", r.URL.Redacted())
	}
	return t.provider.RoundTrip(r)
}

// installProviderTransport replaces the default transport because the exported
// adapter Run constructs its vendor client without a transport parameter. It is
// installed before the companion starts and restored after it stops.
//
//nolint:reassign // Temporarily replaces the process-wide transport for this journey.
func installProviderTransport(t *testing.T, provider http.RoundTripper) {
	t.Helper()
	previous := http.DefaultTransport
	http.DefaultTransport = journeyTransport{previous: previous, provider: provider}
	t.Cleanup(func() { http.DefaultTransport = previous })
}

func startCore(t *testing.T) (string, string) {
	t.Helper()
	broker := coreharness.StartNATS(t)
	core := coreharness.Start(t, hearthd.Config{
		HouseholdTimezone: "UTC",
		NATSURL:           broker.ClientURL(),
		SQLitePath:        dbtest.MigratedPath(t),
	})
	return "http://" + core.Address, broker.ClientURL()
}

func startCompanion(t *testing.T, config augustapp.Config, transport http.RoundTripper) (context.CancelFunc, func()) {
	t.Helper()
	if transport != nil {
		installProviderTransport(t, transport)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	var result error
	go func() { result = augustapp.Run(ctx, config, slog.New(slog.DiscardHandler)); close(done) }()
	join := func() {
		t.Helper()
		select {
		case <-done:
			if result != nil {
				t.Error(result)
			}
		case <-time.After(10 * time.Second):
			t.Error("companion did not join")
		}
	}
	t.Cleanup(func() { cancel(); join() })
	return cancel, join
}

func waitCondition(t *testing.T, ready func() bool) {
	t.Helper()
	deadline := time.NewTimer(20 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for !ready() {
		select {
		case <-ticker.C:
		case <-deadline.C:
			t.Fatal("August journey condition timed out")
		}
	}
}

func coreRequest(ctx context.Context, base, method, path, body string) (int, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, method, base+path, strings.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	if method == http.MethodPatch {
		request.Header.Set("Content-Type", "application/merge-patch+json")
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	return response.StatusCode, data, err
}

func coreJSON(t *testing.T, base, method, path, body string, target any) {
	t.Helper()
	status, data, err := coreRequest(t.Context(), base, method, path, body)
	if err != nil || status != http.StatusOK {
		t.Fatalf("%s %s: %d %s %v", method, path, status, data, err)
	}
	if err = json.Unmarshal(data, target); err != nil {
		t.Fatal(err)
	}
}
