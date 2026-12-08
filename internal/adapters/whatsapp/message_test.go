package whatsapp_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/adapters/whatsapp"
	"github.com/mholtzscher/hearth/sdk/adapter"
)

const (
	testToken       = "not-a-real-agent-token"
	testRecipient   = "user:test-creator"
	testDestination = "household"
	testEndpoint    = "https://api.whatsapp.com/agent/v1/messages"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return fn(request)
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("read failed") }

func newClient(t *testing.T, roundTrip func(*http.Request) (*http.Response, error)) *whatsapp.Client {
	t.Helper()
	client, err := whatsapp.New(testToken, testRecipient, testDestination, roundTripFunc(roundTrip))
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func jsonResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Body:       io.NopCloser(strings.NewReader(body)),
		Header:     make(http.Header),
	}
}

func successResponse() *http.Response {
	return jsonResponse(http.StatusOK, `{"messages":[{"id":"wamid.test-receipt"}]}`)
}

func TestSendBuildsOneExactRequest(t *testing.T) {
	t.Parallel()
	var request *http.Request
	var raw []byte
	client := newClient(t, func(candidate *http.Request) (*http.Response, error) {
		request = candidate
		var err error
		raw, err = io.ReadAll(candidate.Body)
		if err != nil {
			t.Error(err)
		}
		return successResponse(), nil
	})
	got := client.Send(
		t.Context(),
		testDestination,
		adapter.NotificationMessage{Title: "Freezer", Text: "Too warm"},
	)
	if got != (adapter.NotificationOutcome{Outcome: "accepted", Receipt: "wamid.test-receipt"}) {
		t.Fatalf("outcome=%+v", got)
	}
	if request.Method != http.MethodPost || request.URL.String() != testEndpoint || request.URL.RawQuery != "" {
		t.Fatalf("request=%s %s", request.Method, request.URL)
	}
	if request.GetBody != nil {
		t.Fatal("POST exposes a replayable body")
	}
	if request.Header.Get("Authorization") != "Bearer "+testToken {
		t.Fatalf("authorization=%q", request.Header.Get("Authorization"))
	}
	if request.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("content type=%q", request.Header.Get("Content-Type"))
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"messaging_product": "whatsapp",
		"to":                testRecipient,
		"type":              "text",
		"text":              map[string]any{"body": "Freezer\n\nToo warm"},
	}
	if !reflect.DeepEqual(payload, want) {
		t.Fatalf("payload=%s", raw)
	}
}

func TestSendRendersTitleAndMessageWithinLimits(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		message adapter.NotificationMessage
		body    string
	}{
		{"title", adapter.NotificationMessage{Title: "Freezer", Text: "Too warm"}, "Freezer\n\nToo warm"},
		{"no title", adapter.NotificationMessage{Text: "Too warm"}, "Too warm"},
		{
			"code point bounds",
			adapter.NotificationMessage{
				Title: strings.Repeat("😀", 256),
				Text:  strings.Repeat("😀", 2000),
			},
			strings.Repeat("😀", 256) + "\n\n" + strings.Repeat("😀", 2000),
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var body string
			client := newClient(t, func(request *http.Request) (*http.Response, error) {
				var payload struct {
					Text struct {
						Body string `json:"body"`
					} `json:"text"`
				}
				if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
					t.Error(err)
				}
				body = payload.Text.Body
				return successResponse(), nil
			})
			got := client.Send(t.Context(), testDestination, test.message)
			if got.Outcome != "accepted" {
				t.Fatalf("outcome=%+v", got)
			}
			if body != test.body {
				t.Fatalf("body=%q", body)
			}
		})
	}
}

func TestLocalGuardsDoNotSubmit(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	client := newClient(t, func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		return successResponse(), nil
	})
	for _, test := range []struct {
		name    string
		key     string
		message adapter.NotificationMessage
		reason  string
	}{
		{"missing key", "missing", adapter.NotificationMessage{Text: "test"}, "destination_unknown"},
		{"blank message", testDestination, adapter.NotificationMessage{Text: " \n"}, "invalid_message"},
		{"overlong message", testDestination, adapter.NotificationMessage{Text: strings.Repeat("x", 2001)}, "invalid_message"},
		{"overlong title", testDestination, adapter.NotificationMessage{Title: strings.Repeat("x", 257), Text: "test"}, "invalid_message"},
		{"invalid message utf8", testDestination, adapter.NotificationMessage{Text: "\xff"}, "invalid_message"},
		{"invalid title utf8", testDestination, adapter.NotificationMessage{Title: "\xff", Text: "test"}, "invalid_message"},
	} {
		got := client.Send(t.Context(), test.key, test.message)
		if got.Outcome != "rejected" || got.ReasonCode != test.reason {
			t.Errorf("%s: outcome=%+v", test.name, got)
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("guards submitted: %d", calls.Load())
	}
}

func TestNewRejectsInvalidCredentials(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, token, recipient, key string
	}{
		{"blank token", "", testRecipient, testDestination},
		{"oversized token", strings.Repeat("t", 4097), testRecipient, testDestination},
		{"multiline token", "token\nsecond", testRecipient, testDestination},
		{"token control", "token\tsecond", testRecipient, testDestination},
		{"token space", "token second", testRecipient, testDestination},
		{"token nonbreaking space", "token\u00a0second", testRecipient, testDestination},
		{"invalid token utf8", "\xff", testRecipient, testDestination},
		{"blank recipient", testToken, "", testDestination},
		{"missing prefix", testToken, "15551234567", testDestination},
		{"empty id", testToken, "user:", testDestination},
		{"recipient whitespace", testToken, "user:test creator", testDestination},
		{"recipient nonbreaking space", testToken, "user:test\u00a0creator", testDestination},
		{"recipient control", testToken, "user:test\x01creator", testDestination},
		{"recipient newline", testToken, "user:test\ncreator", testDestination},
		{"blank key", testToken, testRecipient, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			client, err := whatsapp.New(test.token, test.recipient, test.key, nil)
			if err == nil || client != nil {
				t.Fatalf("accepted credentials: %+v", client)
			}
			for _, secret := range []string{test.token, test.recipient} {
				if secret != "" && secret != "user:" && strings.Contains(err.Error(), secret) {
					t.Fatalf("error leaked a credential: %q", err)
				}
			}
		})
	}
	if !whatsapp.ValidRecipientID(testRecipient) {
		t.Fatal("valid recipient rejected")
	}
	longRecipient := "user:" + strings.Repeat("a", 512)
	if !whatsapp.ValidRecipientID(longRecipient) {
		t.Fatal("opaque recipient length was capped")
	}
	if !whatsapp.ValidToken("token-with.punctuation_123") {
		t.Fatal("valid token rejected")
	}
}

func TestSuccessReceiptValidation(t *testing.T) {
	t.Parallel()
	maximum := "wamid." + strings.Repeat("a", 250)
	for _, test := range []struct {
		name, body, status, receipt string
	}{
		{"valid", `{"messages":[{"id":"wamid.abc-123"}]}`, "accepted", "wamid.abc-123"},
		{"maximum length", `{"messages":[{"id":"` + maximum + `"}]}`, "accepted", maximum},
		{"space in id", `{"messages":[{"id":"wamid.abc def"}]}`, "invalid_response", ""},
		{"escaped newline in id", `{"messages":[{"id":"wamid.abc\ndef"}]}`, "invalid_response", ""},
		{"tab in id", `{"messages":[{"id":"wamid.abc\tdef"}]}`, "invalid_response", ""},
		{"missing messages", `{}`, "invalid_response", ""},
		{"empty messages", `{"messages":[]}`, "invalid_response", ""},
		{"multiple messages", `{"messages":[{"id":"wamid.one"},{"id":"wamid.two"}]}`, "invalid_response", ""},
		{"empty id", `{"messages":[{"id":""}]}`, "invalid_response", ""},
		{"missing prefix", `{"messages":[{"id":"abc"}]}`, "invalid_response", ""},
		{"empty after prefix", `{"messages":[{"id":"wamid."}]}`, "invalid_response", ""},
		{"numeric id", `{"messages":[{"id":123}]}`, "invalid_response", ""},
		{"null messages", `{"messages":null}`, "invalid_response", ""},
		{"malformed", `not json`, "invalid_response", ""},
		{"trailing json", `{"messages":[{"id":"wamid.one"}]}{}`, "invalid_response", ""},
		{"overlong id", `{"messages":[{"id":"` + maximum + `a"}]}`, "invalid_response", ""},
		{"oversized", `{"messages":[{"id":"wamid.` + strings.Repeat("a", 70*1024) + `"}]}`, "invalid_response", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			client := newClient(t, func(*http.Request) (*http.Response, error) {
				return jsonResponse(http.StatusOK, test.body), nil
			})
			got := client.Send(t.Context(), testDestination, adapter.NotificationMessage{Text: "test"})
			if got.Outcome == "accepted" {
				if test.status != "accepted" || got.Receipt != test.receipt {
					t.Fatalf("outcome=%+v", got)
				}
				return
			}
			if got.Outcome != "unknown" || got.ReasonCode != test.status {
				t.Fatalf("outcome=%+v", got)
			}
		})
	}
}

func TestProviderStatusMatrix(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, body, outcome, reason string
		status                      int
	}{
		{"invalid token", `{"error":{"code":100,"message":"invalid token"}}`, "rejected", "provider_forbidden", 400},
		{"invalid message field", `{"error":{"code":100,"message":"text.body"}}`, "rejected", "invalid_message", 400},
		{"unrelated field clue", `{"error":{"code":100,"message":"access token expired","error_data":{"details":"text.body"}}}`, "rejected", "provider_forbidden", 400},
		{"bad request auth code", `{"error":{"code":190}}`, "rejected", "provider_forbidden", 400},
		{"invalid parameter", `{"error":{"code":131009}}`, "rejected", "invalid_message", 400},
		{"unauthorized", `{"error":{"code":190}}`, "rejected", "provider_forbidden", 401},
		{"wrong creator", `{"error":{"code":131005}}`, "rejected", "provider_forbidden", 403},
		{"rate limited", `{"error":{"code":130429}}`, "rejected", "provider_rate_limited", 429},
		{"not accepted", `{"error":{"code":131016}}`, "rejected", "provider_rejected", 503},
		{"server error", `{"error":{"code":1}}`, "unknown", "provider_error", 500},
		{"service unavailable", `{}`, "unknown", "provider_error", 503},
		{"other bad request", `{"error":{"code":131000}}`, "rejected", "provider_rejected", 400},
		{"not found", `{}`, "rejected", "provider_rejected", 404},
		{"unexpected success", `{"messages":[{"id":"wamid.one"}]}`, "unknown", "provider_error", 204},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var calls atomic.Int32
			client := newClient(t, func(*http.Request) (*http.Response, error) {
				calls.Add(1)
				return jsonResponse(test.status, test.body), nil
			})
			got := client.Send(t.Context(), testDestination, adapter.NotificationMessage{Text: "test"})
			if got.Outcome != test.outcome || got.ReasonCode != test.reason || calls.Load() != 1 {
				t.Fatalf("outcome=%+v calls=%d", got, calls.Load())
			}
			if strings.Contains(fmt.Sprint(got), test.body) && test.body != "" {
				t.Fatal("provider body leaked into outcome")
			}
		})
	}
}

func TestUntrustedErrorBodyCannotProveExplicitRejection(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name  string
		reply func(*http.Request) (*http.Response, error)
	}{
		{"read error", func(*http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusServiceUnavailable,
				Body:       io.NopCloser(failingReader{}),
				Header:     make(http.Header),
			}, nil
		}},
		{"over budget", func(*http.Request) (*http.Response, error) {
			return jsonResponse(
				http.StatusServiceUnavailable,
				`{"error":{"code":131016}}`+strings.Repeat("x", 64*1024),
			), nil
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			client := newClient(t, func(request *http.Request) (*http.Response, error) {
				return test.reply(request)
			})
			got := client.Send(t.Context(), testDestination, adapter.NotificationMessage{Text: "test"})
			if got.Outcome != "unknown" || got.ReasonCode != "provider_error" {
				t.Fatalf("outcome=%+v", got)
			}
		})
	}
}

func TestRedirectsAreNotFollowed(t *testing.T) {
	t.Parallel()
	for _, status := range []int{301, 302, 303, 307, 308} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			t.Parallel()
			var calls atomic.Int32
			client := newClient(t, func(*http.Request) (*http.Response, error) {
				calls.Add(1)
				response := jsonResponse(status, "redirect")
				response.Header.Set("Location", "https://example.test/other")
				return response, nil
			})
			got := client.Send(t.Context(), testDestination, adapter.NotificationMessage{Text: "test"})
			if got.Outcome != "unknown" || got.ReasonCode != "provider_error" || calls.Load() != 1 {
				t.Fatalf("outcome=%+v calls=%d", got, calls.Load())
			}
		})
	}
}

func TestAmbiguousTransportIsOneAttempt(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name  string
		reply func(*http.Request) (*http.Response, error)
	}{
		{"transport error", func(*http.Request) (*http.Response, error) {
			return nil, errors.New("connection reset")
		}},
		{"response read error", func(*http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(failingReader{}),
				Header:     make(http.Header),
			}, nil
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var calls atomic.Int32
			client := newClient(t, func(request *http.Request) (*http.Response, error) {
				calls.Add(1)
				return test.reply(request)
			})
			got := client.Send(t.Context(), testDestination, adapter.NotificationMessage{Text: "test"})
			if got.Outcome != "unknown" || got.ReasonCode != "transport_error" || calls.Load() != 1 {
				t.Fatalf("outcome=%+v calls=%d", got, calls.Load())
			}
		})
	}
}

func TestCancellationBeforeAndDuringSubmission(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	client := newClient(t, func(request *http.Request) (*http.Response, error) {
		calls.Add(1)
		<-request.Context().Done()
		return nil, request.Context().Err()
	})
	expired, cancelExpired := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancelExpired()
	got := client.Send(expired, testDestination, adapter.NotificationMessage{Text: "test"})
	if got.Outcome != "not_sent" || got.ReasonCode != "deadline_expired" {
		t.Fatalf("expired=%+v", got)
	}
	stopped, cancelStopped := context.WithCancel(t.Context())
	cancelStopped()
	got = client.Send(stopped, testDestination, adapter.NotificationMessage{Text: "test"})
	if got.Outcome != "not_sent" || got.ReasonCode != "destination_unavailable" || calls.Load() != 0 {
		t.Fatalf("stopped=%+v calls=%d", got, calls.Load())
	}
	during, cancelDuring := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancelDuring()
	got = client.Send(during, testDestination, adapter.NotificationMessage{Text: "test"})
	if got.Outcome != "unknown" || got.ReasonCode != "transport_error" || calls.Load() != 1 {
		t.Fatalf("during=%+v calls=%d", got, calls.Load())
	}
}

func TestOverlapIsNotSentAndReleasesInFlight(t *testing.T) {
	t.Parallel()
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	client := newClient(t, func(*http.Request) (*http.Response, error) {
		if calls.Add(1) == 1 {
			close(started)
			<-release
		}
		return successResponse(), nil
	})
	first := make(chan adapter.NotificationOutcome, 1)
	go func() {
		first <- client.Send(t.Context(), testDestination, adapter.NotificationMessage{Text: "first"})
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("first send did not reach the provider")
	}
	got := client.Send(t.Context(), testDestination, adapter.NotificationMessage{Text: "second"})
	if got.Outcome != "not_sent" || got.ReasonCode != "adapter_busy" || calls.Load() != 1 {
		t.Fatalf("overlap=%+v calls=%d", got, calls.Load())
	}
	close(release)
	if got = <-first; got.Outcome != "accepted" {
		t.Fatalf("first=%+v", got)
	}
	if got = client.Send(
		t.Context(),
		testDestination,
		adapter.NotificationMessage{Text: "third"},
	); got.Outcome != "accepted" ||
		calls.Load() != 2 {
		t.Fatalf("after release=%+v calls=%d", got, calls.Load())
	}
}
