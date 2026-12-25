//go:build integration

package whatsapp_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	natsgo "github.com/nats-io/nats.go"

	whatsappapp "github.com/mholtzscher/hearth/adapters/whatsapp/app"
	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
	"github.com/mholtzscher/hearth/tests/journeys/internal/bloodtest"
	"github.com/mholtzscher/hearth/tests/journeys/internal/coretest"
)

type bloodAttempt struct {
	ID            string `json:"id"`
	DestinationID string `json:"destination_id"`
	Status        string `json:"status"`
	Receipt       string `json:"receipt"`
	Reason        string `json:"reason_code"`
	CompletedAt   string `json:"completed_at"`
}

const (
	bloodHost    = "api.whatsapp.com"
	bloodMessage = `{"title":"Freezer","message":"Too warm"}`
)

func bloodConfig(broker string) string {
	return `adapter_id: whatsapp-blood
nats_url: ` + broker + `
recipient_id: ` + integrationRecipient + `
destination:
  key: household
  name: Household alerts
`
}

func startBloodAdapter(t *testing.T, binary, broker string, provider *bloodtest.Provider) *bloodtest.Process {
	t.Helper()
	return bloodtest.Start(t, binary, provider, bloodConfig(broker), map[string]string{
		"WHATSAPP_AGENT_TOKEN": integrationToken,
	})
}

func TestBloodWhatsAppDeliveryAndRestart(t *testing.T) {
	binary := bloodtest.Binary(t, "HEARTH_BLOOD_WHATSAPP")
	t.Setenv("HEARTH_OPENAI_API_KEY", "synthetic-unused-model-key")
	api, broker := startBloodCore(t)
	registrations := observeBloodSubject(t, broker, natswire.NotificationRegistrationWildcard())
	var calls atomic.Int32
	provider := bloodtest.NewProvider(t, bloodHost, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		checkWhatsAppRequest(t, r)
		w.Header().Set("Content-Type", "application/json")
		switch calls.Add(1) {
		case 1:
			_, _ = io.WriteString(w, `{"messages":[{"id":"wamid.test-receipt-1"}]}`)
		case 2:
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"error":{"code":1}}`)
		case 3:
			w.Header().Set("Location", "https://api.whatsapp.com/redirected")
			w.WriteHeader(http.StatusTemporaryRedirect)
		default:
			t.Error("unexpected redirect or replay")
			w.WriteHeader(http.StatusBadRequest)
		}
	}))

	process := startBloodAdapter(t, binary, broker, provider)
	id := api.waitDestination(t, registrations)
	firstHeartbeat := api.waitRuntime(t, "online", "")
	api.waitRuntime(t, "online", firstHeartbeat)
	send := func(want int64) bloodAttempt {
		t.Helper()
		attempt := api.send(t, id)
		if got, rejected := provider.Connections(); got != want || rejected != 0 {
			t.Fatalf("after send %d: %d accepted CONNECTs, %d rejected", want, got, rejected)
		}
		return attempt
	}
	accepted := send(1)
	if accepted.Status != "accepted" || accepted.Receipt != "wamid.test-receipt-1" || calls.Load() != 1 {
		t.Fatalf("accepted attempt: %+v, provider calls: %d", accepted, calls.Load())
	}
	failed := send(2)
	redirect := send(3)
	for _, attempt := range []bloodAttempt{failed, redirect} {
		if attempt.Status != "unknown" || attempt.Reason != "provider_error" {
			t.Fatalf("provider failure: %+v", attempt)
		}
	}
	process.Stop(t)
	api.waitRuntime(t, "offline", "")

	restarted := startBloodAdapter(t, binary, broker, provider)
	if got := api.waitDestination(t, registrations); got != id {
		t.Fatalf("destination changed from %s to %s", id, got)
	}
	restarted.Stop(t)
	api.waitRuntime(t, "offline", "")
	api.checkHistory(t, accepted, failed, redirect)
	if calls.Load() != 3 {
		t.Fatalf("expected three provider calls, got %d", calls.Load())
	}
}

func (api bloodAPI) checkHistory(t *testing.T, expected ...bloodAttempt) {
	t.Helper()
	var history struct{ Items []bloodAttempt }
	api.request(t, "/notifications", "", &history)
	if len(history.Items) != len(expected) {
		t.Fatalf("history: %+v, want %+v", history, expected)
	}
	seen := make(map[string]bool)
	for _, attempt := range expected {
		if seen[attempt.ID] {
			t.Fatalf("duplicate attempt ID: %s", attempt.ID)
		}
		seen[attempt.ID] = true
		if !slices.Contains(history.Items, attempt) {
			t.Fatalf("missing durable attempt %+v in %+v", attempt, history)
		}
	}
}

func TestBloodWhatsAppGoRollback(t *testing.T) {
	binary := bloodtest.Binary(t, "HEARTH_BLOOD_WHATSAPP")
	t.Setenv("HEARTH_OPENAI_API_KEY", "synthetic-unused-model-key")
	api, broker := startBloodCore(t)
	registrations := observeBloodSubject(t, broker, natswire.NotificationRegistrationWildcard())
	var goCalls, bloodCalls atomic.Int32
	respond := func(calls *atomic.Int32, receipt string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			checkWhatsAppRequest(t, r)
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"messages":[{"id":"`+receipt+`"}]}`)
		}
	}
	installProviderTransport(t, respond(&goCalls, "wamid.go"))
	provider := bloodtest.NewProvider(t, bloodHost, respond(&bloodCalls, "wamid.blood"))
	runGo := func() (string, bloodAttempt) {
		t.Helper()
		config := processConfig(t, broker)
		config.AdapterID = "whatsapp-blood"
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- whatsappapp.Run(ctx, config, slog.New(slog.DiscardHandler)) }()
		defer func() {
			cancel()
			awaitRun(t, done)
		}()
		id := api.waitDestination(t, registrations)
		return id, api.send(t, id)
	}
	id, before := runGo()
	api.waitRuntime(t, "offline", "")
	process := startBloodAdapter(t, binary, broker, provider)
	if got := api.waitDestination(t, registrations); got != id {
		t.Fatalf("Blood registered %s, want %s", got, id)
	}
	during := api.send(t, id)
	process.Stop(t)
	api.waitRuntime(t, "offline", "")
	rolledBack, after := runGo()
	api.waitRuntime(t, "offline", "")
	if rolledBack != id || goCalls.Load() != 2 || bloodCalls.Load() != 1 {
		t.Fatalf("rollback %s want %s; calls Go=%d Blood=%d", rolledBack, id, goCalls.Load(), bloodCalls.Load())
	}
	if before.Status != "accepted" || during.Status != "accepted" || after.Status != "accepted" ||
		before.Receipt != "wamid.go" || during.Receipt != "wamid.blood" || after.Receipt != "wamid.go" {
		t.Fatalf("rollback attempts: %+v %+v %+v", before, during, after)
	}
	api.checkHistory(t, before, during, after)
}

type bloodAPI struct {
	address string
	client  *http.Client
}

func startBloodCore(t *testing.T) (bloodAPI, string) {
	t.Helper()
	base, broker := coretest.Start(t)
	// Keep Core traffic independent of the Go adapter's provider transport.
	client := &http.Client{Transport: &http.Transport{}, Timeout: 15 * time.Second}
	t.Cleanup(client.CloseIdleConnections)
	return bloodAPI{address: strings.TrimPrefix(base, "http://"), client: client}, broker
}

func observeBloodSubject(t *testing.T, broker, subject string) *natsgo.Subscription {
	t.Helper()
	conn, err := natsgo.Connect(broker)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(conn.Close)
	registrations, err := conn.SubscribeSync(subject)
	if err != nil {
		t.Fatal(err)
	}
	if err = conn.FlushTimeout(2 * time.Second); err != nil {
		t.Fatal(err)
	}
	return registrations
}

func checkWhatsAppRequest(t *testing.T, r *http.Request) {
	t.Helper()
	if r.Proto != "HTTP/1.1" {
		t.Errorf("provider POST used %s, want HTTP/1.1", r.Proto)
	}
	if r.Method != http.MethodPost || r.RequestURI != "/agent/v1/messages" ||
		r.Header.Get("Authorization") != "Bearer "+integrationToken {
		t.Errorf("unexpected provider request or authorization: %s %s", r.Method, r.RequestURI)
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 4096))
	var payload map[string]any
	want := map[string]any{
		"messaging_product": "whatsapp",
		"to":                integrationRecipient,
		"type":              "text",
		"text":              map[string]any{"body": "Freezer\n\nToo warm"},
	}
	if err != nil || json.Unmarshal(body, &payload) != nil || !reflect.DeepEqual(payload, want) {
		t.Errorf("provider payload: %s (read error: %v)", body, err)
	}
}

func (api bloodAPI) waitDestination(t *testing.T, registrations *natsgo.Subscription) string {
	t.Helper()
	msg, err := registrations.NextMsg(10 * time.Second)
	if err != nil {
		t.Fatalf("waiting for destination registration: %v", err)
	}
	route, err := natswire.ParseNotificationRegistrationSubject(msg.Subject)
	if err != nil || route.AdapterID != "whatsapp-blood" {
		t.Fatalf("unexpected registration subject: %s", msg.Subject)
	}
	var registration struct {
		Data map[string]string `json:"data"`
	}
	if err = json.Unmarshal(msg.Data, &registration); err != nil ||
		!reflect.DeepEqual(registration.Data, map[string]string{"key": "household", "name": "Household alerts"}) {
		t.Fatalf("unexpected registration: %s", msg.Data)
	}
	api.waitRuntime(t, "online", "")
	var destinations struct {
		Items []struct {
			ID, Name  string
			Available bool
		}
	}
	api.request(t, "/notification-destinations", "", &destinations)
	if len(destinations.Items) != 1 || destinations.Items[0].Name != "Household alerts" ||
		!destinations.Items[0].Available || destinations.Items[0].ID == "" {
		t.Fatalf("destinations: %+v", destinations)
	}
	return destinations.Items[0].ID
}

func (api bloodAPI) send(t *testing.T, id string) bloodAttempt {
	t.Helper()
	var attempt bloodAttempt
	api.request(t, "/notification-destinations/"+id+"/notifications",
		bloodMessage, &attempt)
	if attempt.ID == "" || attempt.DestinationID != id || attempt.CompletedAt == "" {
		t.Fatalf("incomplete attempt: %+v", attempt)
	}
	return attempt
}

func (api bloodAPI) request(t *testing.T, path, body string, out any) {
	t.Helper()
	method, want := http.MethodGet, http.StatusOK
	if body != "" {
		method, want = http.MethodPost, http.StatusCreated
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	status, raw, err := coretest.Request(ctx, api.client, api.address, method, "/v1"+path, body)
	if err != nil || status != want {
		t.Fatalf("%s %s: %d %s (%v)", method, path, status, raw, err)
	}
	if err = json.Unmarshal(raw, out); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

func (api bloodAPI) waitRuntime(t *testing.T, want, previousHeartbeat string) string {
	t.Helper()
	timeout := time.NewTimer(10 * time.Second)
	defer timeout.Stop()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for {
		var adapter struct {
			Health struct {
				Status  string
				Runtime struct {
					Status string
					Last   string `json:"last_heartbeat_at"`
				}
			}
		}
		api.request(t, "/adapters/whatsapp-blood", "", &adapter)
		health := adapter.Health
		if health.Runtime.Status == want && (want == "offline" ||
			(health.Status == "healthy" && health.Runtime.Last != "" && health.Runtime.Last != previousHeartbeat)) {
			return health.Runtime.Last
		}
		select {
		case <-timeout.C:
			t.Fatalf("waiting for %s: %+v", want, health)
		case <-ticker.C:
		}
	}
}
