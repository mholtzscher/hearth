//go:build integration

package discord_test

import (
	"io"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

func TestBloodDiscordConcurrentDelivery(t *testing.T) {
	t.Setenv("HEARTH_OPENAI_API_KEY", "synthetic-unused-model-key")
	var calls atomic.Int32
	first := make(chan struct{})
	overlap := make(chan struct{})
	disconnected := make(chan struct{})
	api := newDiscordJourney(t, func(w http.ResponseWriter, r *http.Request) {
		checkWebhook(t, r)
		switch calls.Add(1) {
		case 1:
			close(first)
			select {
			case <-r.Context().Done():
				close(disconnected)
			case <-time.After(12 * time.Second):
				t.Error("blocked POST was never canceled")
			}
			return
		case 2:
			// Neither overlapping send can complete until all three are in flight.
			select {
			case <-overlap:
			case <-r.Context().Done():
				t.Error("second POST canceled before third admission")
				return
			case <-time.After(5 * time.Second):
				t.Error("overlapping sends serialized")
				return
			}
		case 3:
			close(overlap)
		default:
			t.Error("unexpected retry or replay")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"777"}`)
	})
	stop := api.startBlood(t)
	routes := api.ready(t)
	blocked := api.notify(t, routes.home)
	select {
	case <-first:
	case <-time.After(5 * time.Second):
		t.Fatal("first POST never reached provider")
	}
	notify := api.notify(t, routes.home)
	invoke := api.invoke(t, routes.revision)
	accepted, succeeded := notify(), invoke()
	checkAttempt(t, accepted, routes.home, "accepted", "", "777")
	checkInvocation(t, succeeded, routes.revision, "succeeded", "", "777")
	select {
	case <-disconnected:
		t.Fatal("first POST ended before shutdown")
	default:
	}
	stop()
	select {
	case <-disconnected:
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown left provider POST open")
	}
	interrupted := blocked()
	checkAttempt(t, interrupted, routes.home, "unknown", "transport_error", "")
	restarted := api.startBlood(t)
	api.ready(t)
	restarted()
	api.savedAttempt(t, interrupted)
	api.savedAttempt(t, accepted)
	api.savedInvocation(t, succeeded)
	if got := calls.Load(); got != 3 {
		t.Fatalf("provider received %d requests, want 3", got)
	}
}

const forbiddenLimit = 2 * time.Second

func TestBloodDiscordProviderOutcomes(t *testing.T) {
	t.Setenv("HEARTH_OPENAI_API_KEY", "synthetic-unused-model-key")
	var calls atomic.Int32
	canceled := make(chan time.Time, 2)
	checkForbidden := func() {
		t.Helper()
		select {
		case flushed := <-canceled:
			if time.Since(flushed) > forbiddenLimit {
				t.Fatal("403 outcome delayed after final headers")
			}
		case <-time.After(forbiddenLimit):
			t.Fatal("missing cancellation after 403 headers")
		}
	}
	api := newDiscordJourney(t, func(w http.ResponseWriter, r *http.Request) {
		checkWebhook(t, r)
		w.Header().Set("Content-Type", "application/json")
		switch call := calls.Add(1); call {
		case 1, 8:
			holdForbiddenBody(t, w, r, canceled, call == 8)
			return
		case 2, 9:
			w.WriteHeader(http.StatusOK)
		case 3:
			w.Header().Set("Location", "https://discord.com/redirected")
			w.WriteHeader(http.StatusTemporaryRedirect)
		case 4, 10:
			// Drop the connection after reading the entire POST, before any headers.
			panic(http.ErrAbortHandler)
		case 5, 11:
			writePartialResponse(t, w, "HTTP/1.1 403 Forbidden\r\nContent-Length: 10\r\nX-Incomplete: par")
			return
		case 6, 12:
			writePartialResponse(t, w, "HTTP/1.1 103 Early Hints\r\n\r\n")
			return
		case 7, 13:
			writePartialResponse(t, w, "HTTP/1.1 200 OK\r\nContent-Length: 10\r\nX-Incomplete: par")
			return
		default:
			t.Error("unexpected retry or redirect")
			w.WriteHeader(http.StatusBadRequest)
		}
		_, _ = io.WriteString(w, integrationWebhook)
	})
	stop := api.startBlood(t)
	routes := api.ready(t)
	type outcome struct {
		call           int32
		status, reason string
	}
	for _, want := range []outcome{
		{1, "rejected", "provider_forbidden"},
		{2, "unknown", "invalid_response"},
		{3, "unknown", "provider_error"},
		{4, "unknown", "transport_error"}, // Before any headers.
		{5, "unknown", "transport_error"}, // Incomplete 403.
		{6, "unknown", "transport_error"}, // Interim 103 only.
		{7, "unknown", "transport_error"}, // Incomplete 200.
	} {
		attempt := api.notify(t, routes.home)()
		if want.reason == "provider_forbidden" {
			checkForbidden()
		}
		checkAttempt(t, attempt, routes.home, want.status, want.reason, "")
		api.savedAttempt(t, attempt)
		if got := calls.Load(); got != want.call {
			t.Fatalf("after %s: %d provider requests, want %d", want.reason, got, want.call)
		}
	}
	for _, want := range []outcome{
		{8, "failed", "provider_forbidden"},
		{9, "unknown", "invalid_response"},
		{10, "unknown", "transport_error"}, // Before any headers.
		{11, "unknown", "transport_error"}, // Incomplete 403.
		{12, "unknown", "transport_error"}, // Interim 103 only.
		{13, "unknown", "transport_error"}, // Incomplete 200.
	} {
		invocation := api.invoke(t, routes.revision)()
		if want.reason == "provider_forbidden" {
			checkForbidden()
		}
		checkInvocation(t, invocation, routes.revision, want.status, want.reason, "")
		api.savedInvocation(t, invocation)
		if got := calls.Load(); got != want.call {
			t.Fatalf("after Function %s: %d provider requests, want %d", want.reason, got, want.call)
		}
	}
	api.ready(t)
	stop()
	if got := calls.Load(); got != 13 {
		t.Fatalf("after shutdown: %d provider requests, want 13", got)
	}
}

func writePartialResponse(t *testing.T, w http.ResponseWriter, response string) {
	t.Helper()
	// Bypass net/http so it cannot finish the headers or append a final status.
	conn, _, err := http.NewResponseController(w).Hijack()
	if err != nil {
		t.Error("could not hijack provider connection")
		return
	}
	defer conn.Close()
	if _, err = io.WriteString(conn, response); err != nil {
		t.Error("could not write partial response")
	}
}

func holdForbiddenBody(
	t *testing.T, w http.ResponseWriter, r *http.Request, canceled chan<- time.Time, earlyHints bool,
) {
	t.Helper()
	flusher, ok := w.(http.Flusher)
	if !ok {
		t.Error("provider cannot flush headers")
		return
	}
	if earlyHints {
		w.WriteHeader(http.StatusEarlyHints)
	}
	w.WriteHeader(http.StatusForbidden)
	flusher.Flush()
	// The final status is sufficient. Never supply the response body.
	flushed := time.Now()
	select {
	case <-r.Context().Done():
		canceled <- flushed
	case <-time.After(forbiddenLimit):
		t.Error("adapter held the 403 response open waiting for a body")
		panic(http.ErrAbortHandler)
	}
}
