//go:build integration

package whatsapp_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
	"github.com/mholtzscher/hearth/tests/journeys/internal/bloodtest"
	"github.com/mholtzscher/hearth/tests/journeys/internal/coretest"
)

func TestBloodWhatsAppBusyAndShutdown(t *testing.T) {
	binary := bloodtest.Binary(t, "HEARTH_BLOOD_WHATSAPP")
	t.Setenv("HEARTH_OPENAI_API_KEY", "synthetic-unused-model-key")
	api, broker := startBloodCore(t)
	registrations := observeBloodSubject(t, broker, natswire.NotificationRegistrationWildcard())
	blocked := make(chan struct{})
	disconnected := make(chan struct{})
	var calls atomic.Int32
	provider := bloodtest.NewProvider(t, bloodHost, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) != 1 {
			t.Error("overlapping or replayed provider POST")
			w.WriteHeader(http.StatusConflict)
			return
		}
		checkWhatsAppRequest(t, r)
		close(blocked)
		select {
		case <-r.Context().Done():
			close(disconnected)
		case <-time.After(12 * time.Second):
			t.Error("provider request remained open")
		}
	}))
	process := startBloodAdapter(t, binary, broker, provider)
	id := api.waitDestination(t, registrations)
	join := api.beginSend(t, id)
	select {
	case <-blocked:
	case <-time.After(5 * time.Second):
		t.Fatal("provider did not receive the first POST")
	}
	busy := api.send(t, id)
	if busy.Status != "not_sent" || busy.Reason != "adapter_busy" {
		t.Fatalf("overlapping attempt: %+v", busy)
	}
	select {
	case <-disconnected:
		t.Fatal("first POST ended before shutdown")
	default:
	}
	process.Stop(t)
	select {
	case <-disconnected:
	case <-time.After(2 * time.Second):
		t.Fatal("SIGTERM did not cancel the provider POST")
	}
	interrupted := join()
	if interrupted.Status != "unknown" || interrupted.Reason == "" || interrupted.CompletedAt == "" ||
		interrupted.ID == "" || interrupted.DestinationID != id {
		t.Fatalf("interrupted attempt: %+v", interrupted)
	}
	api.waitRuntime(t, "offline", "")
	api.checkHistory(t, busy, interrupted)
	if calls.Load() != 1 {
		t.Fatalf("provider calls: %d", calls.Load())
	}
}

// Keep assertions on the test goroutine while the first HTTP request is outstanding.
func (api bloodAPI) beginSend(t *testing.T, id string) func() bloodAttempt {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	done := make(chan struct{})
	var status int
	var raw []byte
	var err error
	go func() {
		defer close(done)
		status, raw, err = coretest.Request(ctx, api.client, api.address, http.MethodPost,
			"/v1/notification-destinations/"+id+"/notifications", bloodMessage)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return func() bloodAttempt {
		t.Helper()
		<-done
		if err != nil || status != http.StatusCreated {
			t.Fatalf("interrupted send: %d %s (%v)", status, raw, err)
		}
		var attempt bloodAttempt
		if decodeErr := json.Unmarshal(raw, &attempt); decodeErr != nil {
			t.Fatal(decodeErr)
		}
		return attempt
	}
}

func TestBloodWhatsAppInvalidTokenBeforeClaim(t *testing.T) {
	binary := bloodtest.Binary(t, "HEARTH_BLOOD_WHATSAPP")
	t.Setenv("HEARTH_OPENAI_API_KEY", "synthetic-unused-model-key")
	api, broker := startBloodCore(t)
	claims := observeBloodSubject(t, broker, natswire.AdapterClaimWildcard())
	provider := bloodtest.NewProvider(t, bloodHost, http.NotFoundHandler())
	// File contents are outside the process helper's environment redaction.
	const sentinel = "synthetic-private-sentinel"
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte(sentinel+" invalid\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	config := bloodConfig(broker) + "token_file: " + path + "\n"
	process := bloodtest.Start(t, binary, provider, config, map[string]string{"WHATSAPP_AGENT_TOKEN": integrationToken})
	output, err := process.Wait(t)
	if err == nil || !strings.Contains(output, "token_unavailable") {
		t.Fatal("expected a nonzero exit with token_unavailable")
	}
	if strings.Contains(output, sentinel) || strings.Contains(output, integrationRecipient) ||
		strings.Contains(output, path) || strings.Contains(output, "[redacted]") {
		t.Fatal("token diagnostic exposed private configuration")
	}
	var adapters struct{ Items []json.RawMessage }
	api.request(t, "/adapters", "", &adapters)
	pending, _, pendingErr := claims.Pending()
	if pendingErr != nil || pending != 0 || len(adapters.Items) != 0 {
		t.Fatalf("invalid token: claims=%d adapters=%d (%v)", pending, len(adapters.Items), pendingErr)
	}
	if accepted, rejected := provider.Connections(); accepted != 0 || rejected != 0 {
		t.Fatal("invalid configuration contacted the provider")
	}
}

func TestBloodWhatsAppUntrustedProviderCA(t *testing.T) {
	binary := bloodtest.Binary(t, "HEARTH_BLOOD_WHATSAPP")
	t.Setenv("HEARTH_OPENAI_API_KEY", "synthetic-unused-model-key")
	api, broker := startBloodCore(t)
	registrations := observeBloodSubject(t, broker, natswire.NotificationRegistrationWildcard())
	provider := bloodtest.NewProvider(t, bloodHost, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("HTTP request reached a provider with an untrusted certificate")
	}))
	// Keep the original endpoint and give only the child an unrelated trust root.
	provider.CAFile = bloodtest.NewProvider(t, bloodHost, http.NotFoundHandler()).CAFile
	process := startBloodAdapter(t, binary, broker, provider)
	id := api.waitDestination(t, registrations)
	attempt := api.send(t, id)
	process.Stop(t)
	if accepted, _ := provider.Connections(); accepted == 0 {
		t.Fatal("no CONNECT to the untrusted provider")
	}
	api.checkTransportFailure(t, attempt)
}

func TestBloodWhatsAppTruncatedReceiptWithTokenFile(t *testing.T) {
	binary := bloodtest.Binary(t, "HEARTH_BLOOD_WHATSAPP")
	t.Setenv("HEARTH_OPENAI_API_KEY", "synthetic-unused-model-key")
	api, broker := startBloodCore(t)
	registrations := observeBloodSubject(t, broker, natswire.NotificationRegistrationWildcard())
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte(integrationToken+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	provider := bloodtest.NewProvider(t, bloodHost, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		checkWhatsAppRequest(t, r)
		// The JSON is valid, but the HTTP response ends one byte short.
		const receipt = `{"messages":[{"id":"` + telemetryReceipt + `"}]}`
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Length", strconv.Itoa(len(receipt)+1))
		w.Header().Set("Connection", "close")
		if _, err := io.WriteString(w, receipt); err != nil {
			t.Errorf("writing receipt: %v", err)
		}
	}))
	config := bloodConfig(broker) + "token_file: " + path + "\n"
	export, collector := startBloodCollector(t)
	process := bloodtest.Start(t, binary, provider, config, map[string]string{
		"OTEL_EXPORTER_OTLP_ENDPOINT": collector.URL,
	})
	id := api.waitDestination(t, registrations)
	attempt := api.send(t, id)
	process.Stop(t)
	collector.Close()
	output, _ := process.Wait(t)
	checkBloodRedaction(t, output)
	if got := calls.Load(); got != 1 {
		t.Fatalf("provider POSTs: got %d, want 1", got)
	}
	api.checkTransportFailure(t, attempt)
	export.checkHTTP(t, 2, "request_failed", "")
}

func (api bloodAPI) checkTransportFailure(t *testing.T, attempt bloodAttempt) {
	t.Helper()
	if attempt.Status != "unknown" || attempt.Reason != "transport_error" || attempt.Receipt != "" {
		t.Fatalf("unexpected transport failure evidence: %+v", attempt)
	}
	api.checkHistory(t, attempt)
}
