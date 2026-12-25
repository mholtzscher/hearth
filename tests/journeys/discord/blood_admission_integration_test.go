//go:build integration

package discord_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	natsgo "github.com/nats-io/nats.go"

	contractsv1 "github.com/mholtzscher/hearth/sdk/contracts/v1"
	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
	"github.com/mholtzscher/hearth/tests/journeys/internal/bloodtest"
)

func TestBloodDiscordAdmission(t *testing.T) {
	t.Parallel()
	t.Run("catalog_retry", testDiscordCatalogRetry)
	t.Run("destination_and_heartbeat", testDiscordDestinationAndHeartbeat)
}

func testDiscordCatalogRetry(t *testing.T) {
	t.Parallel()
	p, first := startDiscordAdmission(t, true)
	revision := p.catalogRevision(first)
	// Withhold the catalog ACK. Both routes must already answer.
	p.checkNotification("household", -time.Second, "not_sent", "deadline_expired")
	p.checkNotification("missing", time.Second, "rejected", "destination_unknown")
	unexpected := p.sendConflictingAttempt()
	const wrong = "afc_018f0000-0000-7000-8000-000000000099"
	p.invoke(wrong, "send_message", "household", time.Second, "not_executed", "catalog_changed")
	p.invoke(revision, "missing", "household", time.Second, "not_executed", "function_unavailable")
	p.invoke(revision, "send_message", "household", -time.Second, "not_executed", "deadline_expired")
	p.invoke(revision, "send_message", "missing", time.Second, "not_executed", "invalid_input")
	if p.posts.Load() != 0 {
		t.Fatal("rejected work reached Discord")
	}
	p.invoke(revision, "send_message", "household", 3*time.Second, "succeeded", "")
	if p.posts.Load() != 1 {
		t.Fatal("expected one successful POST before registration acknowledgement")
	}
	// Start the deadline while a new catalog attempt is awaiting its ACK.
	p.freshRetry(first)
	started := time.Now()
	p.invoke(revision, "send_message", "household", 600*time.Millisecond, "unknown", "outcome_timeout")
	if time.Since(started) < 500*time.Millisecond {
		t.Fatal("stalled invocation reported timeout before its deadline")
	}

	p.reply(p.freshRetry(first), contractsv1.AdapterFunctionRegistrationRequestSchemaID,
		contractsv1.AdapterFunctionRegistrationResponseSchemaID,
		`{"status":"rejected","reason_code":"stale_runtime"}`)
	p.checkFenced()
	if count, _, err := unexpected.Pending(); err != nil || count != 0 {
		t.Fatalf("conflicting attempt identities received %d replies: %v", count, err)
	}
}

func testDiscordDestinationAndHeartbeat(t *testing.T) {
	t.Parallel()
	p, first := startDiscordAdmission(t, false)
	revision := p.catalogRevision(first)
	p.reply(first, contractsv1.AdapterFunctionRegistrationRequestSchemaID,
		contractsv1.AdapterFunctionRegistrationResponseSchemaID,
		fmt.Sprintf(`{"status":"accepted","catalog_revision":%q}`, revision))

	destination := p.registration()
	reg, err := natswire.Decode[map[string]string](
		p.validator,
		contractsv1.NotificationRegistrationRequestSchemaID,
		destination.Data,
	)
	if err != nil || destination.Subject != p.route+".notification-destination.register" ||
		reg.Data["key"] != "household" {
		t.Fatal("invalid Discord destination registration")
	}
	p.invoke(revision, "send_message", "household", 600*time.Millisecond, "succeeded", "")
	if got := p.posts.Load(); got != 1 {
		t.Fatalf("expected one POST before destination acknowledgement, got %d", got)
	}
	// An acceptance without the response envelope must not complete registration.
	if err = p.freshRetry(destination).Respond([]byte(`{"status":"accepted"}`)); err != nil {
		t.Fatal(err)
	}
	p.reply(p.freshRetry(destination), contractsv1.NotificationRegistrationRequestSchemaID,
		contractsv1.NotificationRegistrationResponseSchemaID,
		`{"status":"accepted","destination_id":"ndst_018f0000-0000-7000-8000-000000000001"}`)

	heartbeat := p.next()
	health, err := natswire.Decode[struct {
		ExternalSystem struct {
			Status string `json:"status"`
		} `json:"external_system"`
	}](p.validator, contractsv1.AdapterHeartbeatRequestSchemaID, heartbeat.Data)
	if err != nil || heartbeat.Subject != p.route+".heartbeat" || health.Data.ExternalSystem.Status != "healthy" {
		t.Fatal("expected healthy Discord heartbeat")
	}
	p.invoke(revision, "send_message", "household", 600*time.Millisecond, "succeeded", "")
	if got := p.posts.Load(); got != 2 {
		t.Fatalf("expected one additional POST before heartbeat acknowledgement, got %d", got)
	}
	p.reply(heartbeat, contractsv1.AdapterHeartbeatRequestSchemaID, contractsv1.AdapterHeartbeatResponseSchemaID,
		`{"status":"rejected","error":{"code":"runtime_fenced","message":"runtime replaced"}}`)
	p.checkFenced()
}

func (p *discordWire) checkFenced() {
	t := p.t
	t.Helper()
	expectDiscordExit(t, p.process)
	if err := p.core.FlushTimeout(time.Second); err != nil {
		t.Fatal(err)
	}
	if count, _, err := p.requests.Pending(); err != nil || count != 0 {
		t.Fatalf("unexpected adapter requests after fencing: %d, %v", count, err)
	}
	if p.posts.Load() != 2 {
		t.Fatalf("expected exactly two POSTs, got %d", p.posts.Load())
	}
	if accepted, rejected := p.provider.Connections(); accepted == 0 || rejected != 0 {
		t.Fatalf("unexpected CONNECT counts: %d accepted, %d rejected", accepted, rejected)
	}
}

func startDiscordAdmission(t *testing.T, stallSecond bool) (*discordWire, *natsgo.Msg) {
	t.Helper()
	binary := bloodtest.Binary(t, "HEARTH_BLOOD_DISCORD")
	validator, err := contractsv1.Compile()
	if err != nil {
		t.Fatal(err)
	}
	core, requests := discordWireBroker(t)
	p := &discordWire{
		inboxes:   make(map[string]bool),
		t:         t,
		core:      core,
		requests:  requests,
		validator: validator,
		until:     time.Now().Add(20 * time.Second),
	}
	p.provider = discordWireProvider(t, &p.posts, stallSecond)
	p.process = startDiscordWire(t, binary, core.ConnectedUrl(), p.provider, integrationWebhook, "", discordTraceEnv(t))
	p.acceptClaim()
	return p, p.registration()
}

func discordTraceEnv(t *testing.T) map[string]string {
	t.Helper()
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, "{}")
	}))
	t.Cleanup(sink.Close)
	return map[string]string{"OTEL_EXPORTER_OTLP_ENDPOINT": sink.URL}
}

func discordWireProvider(t *testing.T, posts *atomic.Int32, stallSecond bool) *bloodtest.Provider {
	t.Helper()
	return bloodtest.NewProvider(t, "discord.com", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		checkDiscordWirePost(t, r)
		ordinal := posts.Add(1)
		switch {
		case ordinal == 1 || (ordinal == 2 && !stallSecond):
			w.Header().Set("Content-Type", "application/json")
			if _, err := io.WriteString(w, `{"id":"123456789"}`); err != nil {
				t.Error(err)
			}
		case ordinal == 2:
			// No receipt: the invocation must finish on its own absolute deadline.
			select {
			case <-r.Context().Done():
			case <-t.Context().Done():
			}
		default:
			t.Error("unexpected webhook replay")
		}
	}))
}

func (p *discordWire) acceptClaim() {
	p.t.Helper()
	claim := p.next()
	request, err := natswire.Decode[map[string]string](p.validator, contractsv1.AdapterClaimRequestSchemaID, claim.Data)
	if err != nil || claim.Subject != discordWireSubject+".claim" || request.Data["adapter_id"] != "discord-blood" {
		p.t.Fatal("invalid Discord claim")
	}
	p.route = discordWireSubject + ".runtime." + request.Data["runtime_id"]
	p.reply(claim, contractsv1.AdapterClaimRequestSchemaID, contractsv1.AdapterClaimResponseSchemaID,
		`{"status":"accepted"}`)
}

func (p *discordWire) catalogRevision(first *natsgo.Msg) string {
	p.t.Helper()
	catalog, err := natswire.Decode[struct {
		Revision  string `json:"catalog_revision"`
		Functions []struct {
			Key string `json:"key"`
		} `json:"functions"`
	}](p.validator, contractsv1.AdapterFunctionRegistrationRequestSchemaID, first.Data)
	if err != nil || first.Subject != p.route+".function-register" || catalog.ID != catalog.Data.Revision ||
		len(catalog.Data.Functions) != 1 || catalog.Data.Functions[0].Key != "send_message" {
		p.t.Fatal("invalid Discord Function registration")
	}
	return catalog.ID
}

// A valid envelope with conflicting attempt identities must be ignored.
func (p *discordWire) sendConflictingAttempt() *natsgo.Subscription {
	p.t.Helper()
	inbox := natsgo.NewInbox()
	unexpected, err := p.core.SubscribeSync(inbox)
	if err != nil {
		p.t.Fatal(err)
	}
	bad := notificationPayload(p.t, "household", time.Now().Add(5*time.Second))
	attempt, err := natswire.Decode[map[string]string](p.validator, contractsv1.NotificationSendRequestSchemaID, bad)
	if err != nil {
		p.t.Fatal(err)
	}
	attempt.Data["attempt_id"] = "ntf_018f0000-0000-7000-8000-000000000099"
	bad, err = natswire.Encode(p.validator, contractsv1.NotificationSendRequestSchemaID, attempt)
	if err != nil {
		p.t.Fatal(err)
	}
	if err = p.core.PublishRequest(p.route+".notification.send", inbox, bad); err != nil {
		p.t.Fatal(err)
	}
	return unexpected
}

func (p *discordWire) freshRetry(first *natsgo.Msg) *natsgo.Msg {
	p.t.Helper()
	// Serialized probes may outlast several request inboxes. Check every
	// queued retry, then return the next one as soon as it arrives.
	for {
		count, _, err := p.requests.Pending()
		if err != nil {
			p.t.Fatal(err)
		}
		retry := p.registration()
		if retry.Subject != first.Subject || !bytes.Equal(first.Data, retry.Data) ||
			!reflect.DeepEqual(retry.Header, first.Header) {
			p.t.Fatal("registration retry changed subject, identity, bytes or headers")
		}
		if count != 0 {
			continue
		}
		return retry
	}
}

func checkDiscordWirePost(t *testing.T, r *http.Request) {
	t.Helper()
	if r.Method != http.MethodPost || "https://discord.com"+r.URL.RequestURI() != integrationWebhook+"?wait=true" ||
		!strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		t.Error("unexpected Discord webhook method, URL or media type")
	}
	var got any
	body, err := io.ReadAll(io.LimitReader(r.Body, 4096))
	want := map[string]any{
		"embeds":           []any{map[string]any{"title": "Freezer", "description": "Too warm @everyone"}},
		"allowed_mentions": map[string]any{"parse": []any{}},
	}
	if err != nil || json.Unmarshal(body, &got) != nil || !reflect.DeepEqual(got, want) {
		t.Error("expected one exact embed and disabled mention parsing")
	}
}

type discordWire struct {
	process   *bloodtest.Process
	provider  *bloodtest.Provider
	posts     atomic.Int32
	inboxes   map[string]bool
	t         *testing.T
	core      *natsgo.Conn
	requests  *natsgo.Subscription
	validator *contractsv1.Validator
	until     time.Time
	route     string
	sequence  int
}

func (p *discordWire) next() *natsgo.Msg {
	p.t.Helper()
	msg, err := p.requests.NextMsg(min(6*time.Second, time.Until(p.until)))
	if err != nil {
		p.t.Fatal(err)
	}
	if bytes.Contains(msg.Data, []byte("not-real-credential")) ||
		bytes.Contains(msg.Data, []byte("private-discord-hook")) {
		p.t.Fatal("adapter request exposed webhook configuration")
	}
	return msg
}

func (p *discordWire) registration() *natsgo.Msg {
	p.t.Helper()
	for {
		msg := p.next()
		if msg.Subject != p.route+".heartbeat" {
			if msg.Reply == "" || p.inboxes[msg.Reply] {
				p.t.Fatal("missing or reused registration attempt inbox")
			}
			p.inboxes[msg.Reply] = true
			return msg
		}
		expiry := time.Now().UTC().Add(time.Minute).Format(time.RFC3339Nano)
		p.reply(msg, contractsv1.AdapterHeartbeatRequestSchemaID, contractsv1.AdapterHeartbeatResponseSchemaID,
			`{"status":"accepted","lease_expires_at":"`+expiry+`"}`)
	}
}

func (p *discordWire) reply(msg *natsgo.Msg, requestSchema, responseSchema, data string) {
	p.t.Helper()
	request, err := natswire.Decode[json.RawMessage](p.validator, requestSchema, msg.Data)
	if err != nil {
		p.t.Fatalf("invalid %s", requestSchema)
	}
	p.sequence++
	payload, err := natswire.Encode(p.validator, responseSchema, natswire.Envelope[json.RawMessage]{
		ID: fmt.Sprintf("rep_018f0000-0000-7000-8000-%012x", p.sequence), Schema: responseSchema,
		EmittedAt: time.Now().UTC().Format(time.RFC3339Nano), CorrelationID: request.CorrelationID,
		CausationID: &request.ID, Data: json.RawMessage(data),
	})
	if err != nil {
		p.t.Fatal(err)
	}
	if err = msg.Respond(payload); err != nil {
		p.t.Fatal(err)
	}
}

const discordTracePrefix = "00-abcd0000000000000000000000000001-"

var discordReplyTrace = regexp.MustCompile("^" + discordTracePrefix + "([0-9a-f]{16})-01$")

func (p *discordWire) tracedRequest(subject string, payload []byte) *natsgo.Msg {
	p.t.Helper()
	const parent = "feed000000000001"
	header := natsgo.Header{"Traceparent": {discordTracePrefix + parent + "-01"}}
	reply, err := p.core.RequestMsg(&natsgo.Msg{Subject: subject, Data: payload, Header: header}, 2*time.Second)
	if err != nil {
		p.t.Fatal(err)
	}
	for key, values := range reply.Header {
		if strings.EqualFold(key, "traceparent") && len(values) == 1 {
			match := discordReplyTrace.FindStringSubmatch(values[0])
			if match != nil && match[1] != parent && match[1] != "0000000000000000" {
				return reply
			}
		}
	}
	p.t.Fatalf("%s: expected sampled reply on the request trace with a new span ID", subject)
	return nil
}

func (p *discordWire) checkNotification(key string, ttl time.Duration, outcome, reason string) {
	p.t.Helper()
	payload := notificationPayload(p.t, key, time.Now().Add(ttl))
	request, err := natswire.Decode[map[string]string](
		p.validator,
		contractsv1.NotificationSendRequestSchemaID,
		payload,
	)
	if err != nil {
		p.t.Fatal(err)
	}
	msg := p.tracedRequest(p.route+".notification.send", payload)
	reply, err := natswire.Decode[map[string]string](
		p.validator,
		contractsv1.NotificationSendResponseSchemaID,
		msg.Data,
	)
	correlated := reply.CorrelationID == request.CorrelationID
	caused := reply.CausationID != nil && *reply.CausationID == request.ID
	identified := reply.Data["attempt_id"] == request.ID
	if err != nil || !correlated || !caused || !identified || reply.Data["outcome"] != outcome ||
		reply.Data["reason_code"] != reason {
		p.t.Fatalf(
			"expected correlated notification reply %s/%s, got %q/%q (decoded=%t correlated=%t causation=%t identity=%t posts=%d)",
			outcome,
			reason,
			reply.Data["outcome"],
			reply.Data["reason_code"],
			err == nil,
			correlated,
			caused,
			identified,
			p.posts.Load(),
		)
	}
}

func (p *discordWire) invoke(revision, key, destination string, ttl time.Duration, status, reason string) {
	p.t.Helper()
	p.sequence++
	suffix := fmt.Sprintf("018f0000-0000-7000-8000-%012x", p.sequence)
	id, correlation := "afi_"+suffix, "cor_"+suffix
	now := time.Now().UTC()
	deadline := now.Add(ttl)
	schema := contractsv1.AdapterFunctionInvokeRequestSchemaID
	payload, err := natswire.Encode(p.validator, schema, natswire.Envelope[map[string]any]{
		ID: id, Schema: schema, EmittedAt: now.Format(time.RFC3339Nano), CorrelationID: correlation,
		Data: map[string]any{
			"invocation_id": id, "catalog_revision": revision, "function_key": key,
			"deadline": deadline.Format(time.RFC3339Nano),
			"arguments": map[string]string{
				"destination": destination, "title": "Freezer", "text": "Too warm @everyone",
			},
		},
	})
	if err != nil {
		p.t.Fatal(err)
	}
	msg := p.tracedRequest(p.route+".function-invoke", payload)
	reply, err := natswire.Decode[struct {
		ID     string            `json:"invocation_id"`
		Status string            `json:"status"`
		Reason string            `json:"reason_code"`
		Result map[string]string `json:"result"`
	}](p.validator, contractsv1.AdapterFunctionInvokeResponseSchemaID, msg.Data)
	correlated := reply.CorrelationID == correlation
	caused := reply.CausationID != nil && *reply.CausationID == id
	identified := reply.Data.ID == id
	if err != nil || !correlated || !caused || !identified || reply.Data.Status != status ||
		reply.Data.Reason != reason {
		p.t.Fatalf(
			"expected correlated Function reply %s/%s, got %q/%q (decoded=%t correlated=%t causation=%t identity=%t posts=%d)",
			status,
			reason,
			reply.Data.Status,
			reply.Data.Reason,
			err == nil,
			correlated,
			caused,
			identified,
			p.posts.Load(),
		)
	}
	if reason == "outcome_timeout" {
		emitted, parseErr := time.Parse(time.RFC3339Nano, reply.EmittedAt)
		if parseErr != nil {
			p.t.Fatal("invalid Function timeout emission timestamp")
		}
		if emitted.Before(deadline) {
			p.t.Fatalf("Function timeout emitted %s before its deadline", deadline.Sub(emitted))
		}
	}
	if status == "succeeded" && !maps.Equal(reply.Data.Result, map[string]string{
		"destination": destination, "receipt": "123456789", "status": "sent",
	}) {
		p.t.Fatal("incorrect Discord Function result")
	}
}
