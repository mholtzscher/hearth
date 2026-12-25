//go:build integration

package discord_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	discordapp "github.com/mholtzscher/hearth/adapters/discord/app"
	adaptersapi "github.com/mholtzscher/hearth/internal/modules/adapters/httpapi"
	notificationsapi "github.com/mholtzscher/hearth/internal/modules/notifications/httpapi"
	"github.com/mholtzscher/hearth/tests/journeys/internal/bloodtest"
	"github.com/mholtzscher/hearth/tests/journeys/internal/coretest"
)

const (
	discordPath      = "/v1/adapters/discord-main"
	functionPath     = discordPath + "/functions/send_message"
	destinationsPath = "/v1/notification-destinations"
	alert            = `{"title":"Freezer","message":"Too warm"}`
	arguments        = `{"destination":"household","text":"Too warm","title":"Freezer"}`
	webhookToken     = "not-real-credential"
	oldWebhookToken  = "synthetic-old-credential"
	oldWebhook       = "https://discord.com/api/webhooks/456/" + oldWebhookToken
)

func TestBloodDiscordRollback(t *testing.T) {
	t.Setenv("HEARTH_OPENAI_API_KEY", "synthetic-unused-model-key")
	var calls atomic.Int32
	var expected atomic.Value
	expected.Store(integrationWebhook)
	handler := func(w http.ResponseWriter, r *http.Request) {
		checkWebhookTarget(t, r, expected.Load().(string))
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"id":"%d"}`, calls.Add(1))
	}
	api := newDiscordJourney(t, handler)
	installProviderTransport(t, handler)
	var first discordRoutes
	for i, start := range []func(*testing.T) func(){api.startGo, api.startBlood, api.startGo} {
		shutdown := start(t)
		routes := api.ready(t)
		if i == 0 {
			first = routes
		} else if routes.home != first.home || routes.old != first.old || routes.fingerprint != first.fingerprint {
			t.Fatalf("registration changed: %+v vs %+v", routes, first)
		}
		var attempts []notificationsapi.AttemptBody
		var invocations []adaptersapi.InvocationBody
		for _, route := range []struct{ key, id, name, webhook string }{
			{"household", routes.home, "Household alerts", integrationWebhook},
			{"old-route", routes.old, "Old route", oldWebhook},
		} {
			expected.Store(route.webhook)
			next := i*4 + len(attempts)*2 + 1
			attempt := api.notify(t, route.id)()
			checkAttempt(t, attempt, route.id, "accepted", "", strconv.Itoa(next))
			if attempt.DestinationName != route.name {
				t.Fatalf("wrong notification destination name for %s", route.key)
			}
			invocation := api.invokeDestination(t, routes.revision, route.key)()
			checkDestinationInvocation(t, invocation, route.key, routes.revision, "succeeded", "", strconv.Itoa(next+1))
			attempts = append(attempts, attempt)
			invocations = append(invocations, invocation)
		}
		shutdown()
		for j, attempt := range attempts {
			api.savedAttempt(t, attempt)
			api.savedInvocation(t, invocations[j])
		}
		if got := calls.Load(); int(got) != (i+1)*4 {
			t.Fatalf("after runtime %d: %d provider requests", i, got)
		}
	}
}

type discordJourney struct {
	binary, address string
	client          *http.Client
	config          discordapp.Config
	provider        *bloodtest.Provider
}

func newDiscordJourney(t *testing.T, handler http.HandlerFunc) discordJourney {
	t.Helper()
	binary := bloodtest.Binary(t, "HEARTH_BLOOD_DISCORD")
	base, broker := coretest.Start(t)
	// Keep Core requests independent of the Go webhook transport.
	client := &http.Client{Transport: &http.Transport{}, Timeout: 15 * time.Second}
	t.Cleanup(client.CloseIdleConnections)
	config := processConfig(t, broker)
	oldPath := filepath.Join(t.TempDir(), "old-webhook")
	if err := os.WriteFile(oldPath, []byte(oldWebhook+"\n"), 0o600); err != nil {
		t.Fatal("could not write old-route webhook file")
	}
	config.Destinations["old-route"] = discordapp.DestinationConfig{Name: "Old route", WebhookURLFile: oldPath}
	return discordJourney{
		binary: binary, address: strings.TrimPrefix(base, "http://"), client: client,
		config: config, provider: bloodtest.NewProvider(t, "discord.com", handler),
	}
}

func (api discordJourney) startGo(t *testing.T) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- discordapp.Run(ctx, api.config, slog.New(slog.DiscardHandler)) }()
	stop := sync.OnceFunc(func() {
		cancel()
		awaitRun(t, done)
	})
	t.Cleanup(stop)
	return func() {
		stop()
		api.waitHealth(t, "offline")
	}
}

func (api discordJourney) startBlood(t *testing.T) func() {
	t.Helper()
	path := api.config.Destinations["household"].WebhookURLFile
	oldPath := api.config.Destinations["old-route"].WebhookURLFile
	yaml := fmt.Sprintf(`adapter_id: discord-main
nats_url: %s
destinations:
  old-route:
    name: Old route
    webhook_url_file: %q
  household:
    name: Household alerts
    webhook_url_file: %q
`, api.config.NATSURL, oldPath, path)
	process := bloodtest.StartRedacted(t, api.binary, api.provider, yaml, nil,
		webhookToken, path, oldWebhookToken, oldPath)
	return func() {
		t.Helper()
		process.Stop(t)
		output, err := process.Wait(t)
		if err != nil || leaked(output) {
			t.Fatal("unclean exit or webhook data in adapter output")
		}
		if accepted, rejected := api.provider.Connections(); accepted == 0 || rejected != 0 {
			t.Fatalf("CONNECTs: accepted=%d rejected=%d", accepted, rejected)
		}
		api.waitHealth(t, "offline")
	}
}

func leaked(text string) bool {
	return strings.Contains(text, webhookToken) || strings.Contains(text, oldWebhookToken) ||
		strings.Contains(text, "[redacted]") || strings.Contains(text, "/api/webhooks/")
}

func (api discordJourney) unsafeResponse(raw []byte) bool {
	text := string(raw)
	for _, dest := range api.config.Destinations {
		if dest.WebhookURLFile != "" && strings.Contains(text, dest.WebhookURLFile) {
			return true
		}
	}
	return leaked(text)
}

func (api discordJourney) waitHealth(t *testing.T, want string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		status, raw, err := coretest.Request(ctx, api.client, api.address, http.MethodGet, discordPath, "")
		var adapter adaptersapi.AdapterBody
		if err != nil || api.unsafeResponse(raw) || (status != http.StatusNotFound &&
			(status != http.StatusOK || json.Unmarshal(raw, &adapter) != nil)) {
			t.Fatalf("adapter health: HTTP %d, error %v", status, err)
		}
		if runtime := adapter.Health.Runtime; runtime != nil && runtime.Status == want &&
			(want == "offline" || adapter.Health.Status == "healthy") {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("waiting for %s, last health %+v", want, adapter.Health)
		case <-tick.C:
		}
	}
}

type discordRoutes struct {
	home, old, revision, fingerprint string
}

func (api discordJourney) ready(t *testing.T) discordRoutes {
	t.Helper()
	api.waitHealth(t, "online")
	var page struct {
		Items []notificationsapi.DestinationBody `json:"items"`
	}
	api.get(t, destinationsPath, &page)
	ids := make(map[string]string)
	for _, item := range page.Items {
		if item.Available {
			ids[item.Name] = item.ID
		}
	}
	home, old := ids["Household alerts"], ids["Old route"]
	if len(page.Items) != 2 || home == "" || old == "" || home == old {
		t.Fatalf("destinations: %+v", page)
	}
	var fn adaptersapi.FunctionBody
	api.get(t, functionPath, &fn)
	var schema struct {
		Properties map[string]struct {
			Enum []string `json:"enum"`
		} `json:"properties"`
	}
	if !fn.Callable || fn.CatalogRevision == "" || fn.ContractFingerprint == "" ||
		json.Unmarshal(fn.InputSchema, &schema) != nil ||
		!slices.Equal(schema.Properties["destination"].Enum, []string{"household", "old-route"}) {
		t.Fatal("missing callable send_message contract or incorrect destination enum")
	}
	return discordRoutes{home, old, fn.CatalogRevision, fn.ContractFingerprint}
}

func (api discordJourney) get(t *testing.T, path string, out any) {
	t.Helper()
	status, raw, err := coretest.Request(t.Context(), api.client, api.address, http.MethodGet, path, "")
	if err != nil || status != http.StatusOK || api.unsafeResponse(raw) || json.Unmarshal(raw, out) != nil {
		t.Fatalf("invalid or unsafe GET %s: HTTP %d, error %v", path, status, err)
	}
}

// Return a join function so overlapping requests keep assertions on the test goroutine.
func beginPost[T any](t *testing.T, api discordJourney, path, body string, want int) func() T {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	var status int
	var raw []byte
	var err error
	go func() {
		defer close(done)
		status, raw, err = coretest.Request(ctx, api.client, api.address, http.MethodPost, path, body)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return func() T {
		t.Helper()
		<-done
		var out T
		if err != nil || status != want || api.unsafeResponse(raw) || json.Unmarshal(raw, &out) != nil {
			t.Fatalf("invalid or unsafe POST %s: HTTP %d, error %v", path, status, err)
		}
		return out
	}
}

func (api discordJourney) notify(t *testing.T, id string) func() notificationsapi.AttemptBody {
	t.Helper()
	return beginPost[notificationsapi.AttemptBody](t, api, destinationsPath+"/"+id+"/notifications",
		alert, http.StatusCreated)
}

func (api discordJourney) invoke(t *testing.T, revision string) func() adaptersapi.InvocationBody {
	t.Helper()
	return api.invokeDestination(t, revision, "household")
}

func destinationArguments(key string) string {
	return strings.Replace(arguments, `"household"`, strconv.Quote(key), 1)
}

func (api discordJourney) invokeDestination(t *testing.T, revision, key string) func() adaptersapi.InvocationBody {
	t.Helper()
	body := fmt.Sprintf(`{"catalog_revision":%q,"arguments":%s}`, revision, destinationArguments(key))
	return beginPost[adaptersapi.InvocationBody](t, api, functionPath+"/invocations", body, http.StatusOK)
}

func checkAttempt(t *testing.T, a notificationsapi.AttemptBody, id, status, reason, receipt string) {
	t.Helper()
	if a.ID == "" || a.DestinationID != id || a.CompletedAt == nil || a.Status != status ||
		a.ReasonCode != reason || a.Receipt != receipt {
		t.Fatalf("unexpected attempt, want %s %s receipt %s", status, reason, receipt)
	}
}

func checkInvocation(t *testing.T, v adaptersapi.InvocationBody, revision, status, reason, receipt string) {
	t.Helper()
	checkDestinationInvocation(t, v, "household", revision, status, reason, receipt)
}

func checkDestinationInvocation(
	t *testing.T,
	v adaptersapi.InvocationBody,
	key, revision, status, reason, receipt string,
) {
	t.Helper()
	var want string
	if receipt != "" {
		want = fmt.Sprintf(`{"destination":%q,"receipt":%q,"status":"sent"}`, key, receipt)
	}
	if v.ID == "" || v.AdapterID != "discord-main" || v.FunctionKey != "send_message" ||
		v.CatalogRevision != revision || string(v.Arguments) != destinationArguments(key) || v.CompletedAt == nil ||
		v.Status != status || v.ReasonCode != reason || string(v.Result) != want {
		t.Fatalf("unexpected invocation for %s, want %s %s result=%s", key, status, reason, want)
	}
}

func (api discordJourney) savedInvocation(t *testing.T, v adaptersapi.InvocationBody) {
	t.Helper()
	var saved adaptersapi.InvocationBody
	api.get(t, "/v1/adapter-function-invocations/"+v.ID, &saved)
	if !reflect.DeepEqual(saved, v) {
		t.Fatalf("invocation %s changed in history", v.ID)
	}
}

func (api discordJourney) savedAttempt(t *testing.T, a notificationsapi.AttemptBody) {
	t.Helper()
	var saved notificationsapi.AttemptBody
	api.get(t, "/v1/notifications/"+a.ID, &saved)
	if !reflect.DeepEqual(saved, a) {
		t.Fatalf("attempt %s changed in history", a.ID)
	}
}

func checkWebhook(t *testing.T, r *http.Request) {
	t.Helper()
	checkWebhookTarget(t, r, integrationWebhook)
}

func checkWebhookTarget(t *testing.T, r *http.Request, webhook string) {
	t.Helper()
	target := strings.TrimPrefix(webhook, "https://discord.com") + "?wait=true"
	if _, auth := r.Header["Authorization"]; r.Method != http.MethodPost || r.RequestURI != target || auth {
		t.Error("unexpected webhook method, target or authorization")
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 4096))
	var got map[string]any
	want := map[string]any{
		"embeds":           []any{map[string]any{"title": "Freezer", "description": "Too warm"}},
		"allowed_mentions": map[string]any{"parse": []any{}},
	}
	if err != nil || json.Unmarshal(body, &got) != nil || !reflect.DeepEqual(got, want) {
		t.Error("expected a single Freezer embed with mention parsing disabled")
	}
}
