//go:build integration

package whatsapp_test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	natsgo "github.com/nats-io/nats.go"

	whatsappapp "github.com/mholtzscher/hearth/adapters/whatsapp/app"
	"github.com/mholtzscher/hearth/internal/modules/adapters"
	adaptersnats "github.com/mholtzscher/hearth/internal/modules/adapters/nats"
	adapterssqlite "github.com/mholtzscher/hearth/internal/modules/adapters/sqlite"
	"github.com/mholtzscher/hearth/internal/modules/notifications"
	notificationnats "github.com/mholtzscher/hearth/internal/modules/notifications/nats"
	notificationsqlite "github.com/mholtzscher/hearth/internal/modules/notifications/sqlite"
	"github.com/mholtzscher/hearth/internal/platform/db/dbtest"
	"github.com/mholtzscher/hearth/internal/platform/nats/natstest"
	contractsv1 "github.com/mholtzscher/hearth/sdk/contracts/v1"
	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
)

const (
	integrationToken     = "not-a-real-agent-token"
	integrationRecipient = "user:test-creator"
)

// installProviderTransport routes production HTTPS requests to a local TLS
// server. The adapter constructor clones [http.DefaultTransport], so replacing it
// before Run injects the synthetic provider without widening the production API.
//
//nolint:reassign // Routes the process default transport for this journey.
func installProviderTransport(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	previous := http.DefaultTransport
	base, ok := previous.(*http.Transport)
	if !ok {
		t.Fatal("default HTTP transport is not an *http.Transport")
	}
	configured := base.Clone()
	configured.Proxy = nil
	configured.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	if configured.TLSClientConfig == nil {
		configured.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	} else {
		configured.TLSClientConfig = configured.TLSClientConfig.Clone()
	}
	configured.TLSClientConfig.RootCAs = roots
	configured.TLSClientConfig.ServerName = "example.com"
	http.DefaultTransport = configured
	t.Cleanup(func() {
		http.DefaultTransport = previous
		configured.CloseIdleConnections()
	})
}

type coreFixture struct {
	connection    *natsgo.Conn
	validator     *contractsv1.Validator
	runtimes      *adapters.Service
	notifications *notifications.Service
	url           string
}

// Uses the same real Core Session/notification/SQLite boundary as the notifications SDK harness.
func startCore(t *testing.T) coreFixture {
	t.Helper()
	broker := natstest.StartServer(t)
	connection, err := natsgo.Connect(broker.ClientURL())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(connection.Close)
	validator, err := contractsv1.Compile()
	if err != nil {
		t.Fatal(err)
	}
	database := dbtest.OpenMigrated(t, filepath.Join(t.TempDir(), "core.db"))
	repository := adapterssqlite.NewAdapterRepository(database, adapters.DiscardInvocationCompleted)
	runtimes := adapters.NewService(adapterssqlite.AdapterStores(repository), adapters.Dependencies{})
	sessions, err := adaptersnats.StartSessionServer(connection, validator, runtimes, runtimes, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sessions.Close(context.Background()) })
	service, err := notifications.NewService(
		t.Context(),
		notificationsqlite.NewRepository(database, notifications.DiscardAttemptCompleted),
		notificationnats.NewSender(connection, validator),
	)
	if err != nil {
		t.Fatal(err)
	}
	registrations, err := notificationnats.StartRegistrationServer(connection, validator, service, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = registrations.Close(context.Background()) })
	return coreFixture{
		connection:    connection,
		validator:     validator,
		runtimes:      runtimes,
		notifications: service,
		url:           broker.ClientURL(),
	}
}

func processConfig(t *testing.T, natsURL string) whatsappapp.Config {
	t.Helper()
	path := filepath.Join(t.TempDir(), "agent-token")
	if err := os.WriteFile(path, []byte(integrationToken+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return whatsappapp.Config{
		AdapterID:   "whatsapp-main",
		NATSURL:     natsURL,
		RecipientID: integrationRecipient,
		TokenFile:   path,
		Destination: whatsappapp.DestinationConfig{Key: "household", Name: " Household alerts "},
	}
}

func waitReady(t *testing.T, core coreFixture, count int) []notifications.Destination {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		page, err := core.notifications.ListDestinations(ctx, 20, "")
		if err != nil {
			t.Fatal(err)
		}
		instance, getErr := core.runtimes.GetAdapter(ctx, "whatsapp-main")
		if len(page.Items) == count && getErr == nil && instance.Health.Status == adapters.AdapterHealthHealthy {
			return page.Items
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatal("process not ready")
		}
	}
}

func sendInput(t *testing.T, id notifications.DestinationID) notifications.SendInput {
	t.Helper()
	attemptID, err := notifications.NewAttemptID()
	if err != nil {
		t.Fatal(err)
	}
	return notifications.SendInput{
		AttemptID:     attemptID,
		DestinationID: id,
		Message:       notifications.Message{Title: "Freezer", Text: "Too warm"},
	}
}

func awaitRun(t *testing.T, result <-chan error) {
	t.Helper()
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown did not join")
	}
}

func destinationNamed(t *testing.T, destinations []notifications.Destination, name string) notifications.Destination {
	t.Helper()
	for _, destination := range destinations {
		if destination.Name == name {
			return destination
		}
	}
	t.Fatalf("missing destination %s", name)
	return notifications.Destination{}
}

func assertRegistrations(t *testing.T, registrations <-chan []byte) {
	t.Helper()
	select {
	case payload := <-registrations:
		if strings.Contains(string(payload), integrationToken) ||
			strings.Contains(string(payload), integrationRecipient) ||
			strings.Contains(string(payload), "recipient") {
			t.Fatal("registration contains private configuration")
		}
		var envelope struct {
			Data map[string]string `json:"data"`
		}
		if err := json.Unmarshal(payload, &envelope); err != nil {
			t.Fatal(err)
		}
		if len(envelope.Data) != 2 || envelope.Data["key"] == "" || envelope.Data["name"] == "" {
			t.Fatalf("registration=%s", payload)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("missing registration")
	}
}

func exerciseSends(t *testing.T, core coreFixture, destination notifications.Destination) {
	t.Helper()
	accepted, err := core.notifications.Send(t.Context(), sendInput(t, destination.ID))
	if err != nil || accepted.Outcome != notifications.Accepted || accepted.Receipt != "wamid.test-receipt-1" {
		t.Fatalf("send=%+v %v", accepted, err)
	}
	saved, err := core.notifications.GetAttempt(t.Context(), accepted.ID)
	if err != nil || saved.Receipt != "wamid.test-receipt-1" {
		t.Fatalf("durable receipt=%+v %v", saved, err)
	}
	failure, err := core.notifications.Send(t.Context(), sendInput(t, destination.ID))
	if err != nil || failure.Outcome != notifications.Unknown || failure.ReasonCode != "provider_error" {
		t.Fatalf("failure=%+v %v", failure, err)
	}
}

func assertRestartAttempts(
	t *testing.T,
	core coreFixture,
	destinationID notifications.DestinationID,
	interruptedID notifications.AttemptID,
) {
	t.Helper()
	attempts, err := core.notifications.ListAttempts(t.Context(), notifications.AttemptFilter{
		DestinationID: destinationID,
		Limit:         20,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(attempts.Items) != 3 {
		t.Fatalf("restart replayed or lost attempts: %d", len(attempts.Items))
	}
	accepted := 0
	foundInterrupted := false
	for _, attempt := range attempts.Items {
		if attempt.Outcome == notifications.Accepted {
			accepted++
		}
		if attempt.ID == interruptedID {
			foundInterrupted = true
			if attempt.Outcome != notifications.Unknown || attempt.ReasonCode == "" ||
				attempt.CompletedAt == nil {
				t.Fatalf("interrupted attempt=%+v", attempt)
			}
		}
	}
	if accepted != 1 || !foundInterrupted {
		t.Fatalf("accepted attempts=%d interrupted durable=%t", accepted, foundInterrupted)
	}
}

// Protects assembled startup ordering, credential-free registration, durable receipts,
// provider isolation, shutdown cancellation and stable additive registration across restart.
//
//nolint:paralleltest // Installs the process-wide default transport for the journey.
func TestProcessRegistersSendsJoinsAndRestarts(
	t *testing.T,
) {
	core := startCore(t)
	config := processConfig(t, core.url)
	registrations := make(chan []byte, 4)
	subscription, err := core.connection.Subscribe(
		natswire.NotificationRegistrationWildcard(),
		func(message *natsgo.Msg) { registrations <- append([]byte(nil), message.Data...) },
	)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = subscription.Unsubscribe() }()
	if err = core.connection.Flush(); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	blocked := make(chan struct{})
	release := make(chan struct{})
	installProviderTransport(t, func(writer http.ResponseWriter, _ *http.Request) {
		switch calls.Add(1) {
		case 1:
			writer.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(writer, `{"messages":[{"id":"wamid.test-receipt-1"}]}`)
		case 2:
			writer.WriteHeader(http.StatusInternalServerError)
			_, _ = fmt.Fprint(writer, integrationToken+" "+integrationRecipient)
		default:
			close(blocked)
			<-release
		}
	})
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	result := make(chan error, 1)
	go func() { result <- whatsappapp.Run(ctx, config, slog.New(slog.DiscardHandler)) }()
	destinations := waitReady(t, core, 1)
	home := destinationNamed(t, destinations, "Household alerts")
	assertRegistrations(t, registrations)
	exerciseSends(t, core, home)
	interruptedInput := sendInput(t, home.ID)
	type sendResult struct {
		attempt notifications.Attempt
		err     error
	}
	interrupted := make(chan sendResult, 1)
	go func() {
		attempt, sendErr := core.notifications.Send(t.Context(), interruptedInput)
		interrupted <- sendResult{attempt: attempt, err: sendErr}
	}()
	select {
	case <-blocked:
	case <-time.After(5 * time.Second):
		t.Fatal("HTTP not admitted")
	}
	stop()
	awaitRun(t, result)
	// The client-side request returns on cancellation; the synthetic server
	// handler is released separately because HTTP/1 does not signal that
	// cancellation to a handler blocked on a nonempty, non-replayable POST.
	close(release)
	var canceled sendResult
	select {
	case canceled = <-interrupted:
	case <-time.After(5 * time.Second):
		t.Fatal("canceled send did not finish")
	}
	if canceled.err != nil || canceled.attempt.Outcome != notifications.Unknown {
		t.Fatalf("canceled send=%+v %v", canceled.attempt, canceled.err)
	}
	saved, err := core.notifications.GetAttempt(t.Context(), canceled.attempt.ID)
	if err != nil || saved.Outcome != notifications.Unknown || saved.CompletedAt == nil {
		t.Fatalf("durable canceled send=%+v %v", saved, err)
	}
	instance, err := core.runtimes.GetAdapter(t.Context(), "whatsapp-main")
	if err != nil || instance.Health.Runtime.Status != "offline" {
		t.Fatalf("release=%+v %v", instance, err)
	}
	restartCtx, stopRestart := context.WithCancel(t.Context())
	defer stopRestart()
	go func() { result <- whatsappapp.Run(restartCtx, config, slog.New(slog.DiscardHandler)) }()
	destinations = waitReady(t, core, 1)
	if got := destinationNamed(t, destinations, "Household alerts"); got.ID != home.ID || !got.Available {
		t.Fatalf("restart identity=%+v", got)
	}
	assertRegistrations(t, registrations)
	assertRestartAttempts(t, core, home.ID, canceled.attempt.ID)
	stopRestart()
	awaitRun(t, result)
	if calls.Load() != 3 {
		t.Fatalf("startup/restart submitted HTTP: %d", calls.Load())
	}
}

func TestInvalidConfigAndSecretsFailBeforeClaim(t *testing.T) {
	t.Parallel()
	core := startCore(t)
	var claims atomic.Int32
	subscription, err := core.connection.Subscribe(natswire.AdapterClaimWildcard(), func(*natsgo.Msg) { claims.Add(1) })
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = subscription.Unsubscribe() }()
	if err = core.connection.Flush(); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name   string
		mutate func(*whatsappapp.Config)
		write  func(string)
	}{
		{
			"blank token",
			func(*whatsappapp.Config) {},
			func(path string) { _ = os.WriteFile(path, []byte("\n"), 0o600) },
		},
		{
			"oversized token",
			func(*whatsappapp.Config) {},
			func(path string) { _ = os.WriteFile(path, []byte(strings.Repeat("x", 4097)), 0o600) },
		},
		{
			"missing token file",
			func(config *whatsappapp.Config) { config.TokenFile = filepath.Join(t.TempDir(), "missing") },
			nil,
		},
		{"phone recipient", func(config *whatsappapp.Config) { config.RecipientID = "15551234567" }, nil},
		{"unstable destination", func(config *whatsappapp.Config) { config.Destination.Key = "Household alerts" }, nil},
	}
	for _, test := range tests {
		config := processConfig(t, core.url)
		test.mutate(&config)
		if test.write != nil {
			test.write(config.TokenFile)
		}
		runErr := whatsappapp.Run(t.Context(), config, slog.New(slog.DiscardHandler))
		if runErr == nil {
			t.Fatalf("%s accepted", test.name)
		}
		if test.name == "phone recipient" && strings.Contains(runErr.Error(), config.RecipientID) {
			t.Fatalf("%s leaked recipient", test.name)
		}
	}
	if claims.Load() != 0 {
		t.Fatalf("claimed before validation: %d", claims.Load())
	}
	if _, err = core.runtimes.GetAdapter(t.Context(), "whatsapp-main"); !errors.Is(err, adapters.ErrAdapterNotFound) {
		t.Fatalf("invalid startup persisted an Adapter: %v", err)
	}
	page, err := core.notifications.ListDestinations(t.Context(), 20, "")
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("invalid startup registered a destination: %+v %v", page, err)
	}
}
