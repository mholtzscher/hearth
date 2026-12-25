//go:build integration

package whatsapp_test

import (
	"fmt"
	"io"
	"net/http"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	natsgo "github.com/nats-io/nats.go"

	contractsv1 "github.com/mholtzscher/hearth/sdk/contracts/v1"
	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
)

func TestBloodAdmissionBeforeRegistrationAndHealthReplies(t *testing.T) {
	t.Parallel()
	for _, stage := range []string{"registration", "healthy"} {
		t.Run(stage, func(t *testing.T) {
			t.Parallel()
			var calls atomic.Int32
			p := startBloodPeer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				checkWhatsAppRequest(t, r)
				calls.Add(1)
				writeBloodReceipt(t, w)
			}), false)

			registration := p.registration()
			if stage == "registration" {
				p.send(1)("accepted", "wamid.admitted")
				p.register(p.retry(registration))
			} else {
				p.register(registration)
				healthy := p.healthy()
				p.send(2)("accepted", "wamid.admitted")
				p.accept(p.retry(healthy))
			}
			p.fence()
			if got := calls.Load(); got != 1 {
				t.Errorf("got %d submissions before %s reply, want one", got, stage)
			}
		})
	}
}

func TestBloodAdmissionRejectsOverlapDuringRenewal(t *testing.T) {
	t.Parallel()
	started, release, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	p := startBloodPeer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		checkWhatsAppRequest(t, r)
		if calls.Add(1) == 1 {
			close(started)
			defer close(finished)
			select {
			case <-release:
			case <-t.Context().Done():
				return
			}
		}
		writeBloodReceipt(t, w)
	}), false)
	p.register(p.registration())
	p.accept(p.healthy())
	original := p.send(1)
	select {
	case <-started:
	case <-time.After(4 * time.Second):
		t.Fatal("original POST never started")
	}
	// A stalled POST must not consume the last send's deadline while rejecting the burst.
	var burst [110]func(string, string)
	for i := range burst {
		burst[i] = p.send(4 + i)
	}
	last := p.sendWithTimeout(4+len(burst), 800*time.Millisecond)
	for _, reply := range burst {
		reply("not_sent", "adapter_busy")
	}
	last("not_sent", "adapter_busy")

	renewal := p.heartbeat()
	second, third := p.send(2), p.send(3)
	if err := p.core.FlushTimeout(time.Second); err != nil {
		t.Fatal(err)
	}
	close(release)
	select {
	case <-finished:
	case <-time.After(2 * time.Second):
		t.Fatal("original POST did not finish")
	}
	p.accept(renewal)
	original("accepted", "wamid.admitted")
	second("not_sent", "adapter_busy")
	third("not_sent", "adapter_busy")
	p.fence()
	if got := calls.Load(); got != 1 {
		t.Errorf("got %d provider submissions, want only the original", got)
	}
}

func writeBloodReceipt(t *testing.T, w http.ResponseWriter) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	const body = `{"messages":[{"id":"wamid.admitted"}]}`
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	if _, err := io.WriteString(w, body); err != nil {
		t.Error(err)
	}
	if err := http.NewResponseController(w).Flush(); err != nil {
		t.Error(err)
	}
}

func (p *bloodPeer) registration() *natsgo.Msg {
	p.t.Helper()
	for {
		msg := p.next()
		switch msg.Subject {
		case p.route + ".heartbeat":
			p.accept(msg)
		case p.route + ".notification-destination.register":
			return msg
		default:
			p.t.Fatalf("unexpected request before registration: %s", msg.Subject)
		}
	}
}

func (p *bloodPeer) healthy() *natsgo.Msg {
	p.t.Helper()
	msg := p.heartbeat()
	request, err := natswire.Decode[map[string]map[string]string](
		p.validator, contractsv1.AdapterHeartbeatRequestSchemaID, msg.Data,
	)
	if err != nil || request.Data["external_system"]["status"] != "healthy" {
		p.t.Fatalf("expected healthy heartbeat, got %s: %v", msg.Data, err)
	}
	return msg
}

// Publish immediately; callers can keep multiple sends outstanding before checking replies.
func (p *bloodPeer) send(number int) func(string, string) {
	p.t.Helper()
	return p.sendWithTimeout(number, 15*time.Second)
}

func (p *bloodPeer) sendWithTimeout(number int, timeout time.Duration) func(string, string) {
	p.t.Helper()
	suffix := fmt.Sprintf("018f0000-0000-7000-8000-%012x", number)
	id, correlation := "ntf_"+suffix, "cor_"+suffix
	now := time.Now().UTC()
	schema := contractsv1.NotificationSendRequestSchemaID
	payload, err := natswire.Encode(p.validator, schema, natswire.Envelope[map[string]string]{
		ID: id, Schema: schema, EmittedAt: now.Format(time.RFC3339Nano), CorrelationID: correlation,
		Data: map[string]string{
			"attempt_id": id, "local_key": "household", "title": "Freezer", "message": "Too warm",
			"deadline": now.Add(timeout).Format(time.RFC3339Nano),
		},
	})
	if err != nil {
		p.t.Fatal(err)
	}
	inbox := natsgo.NewInbox()
	replies, err := p.core.SubscribeSync(inbox)
	if err != nil {
		p.t.Fatal(err)
	}
	if err = p.core.PublishRequest(p.route+".notification.send", inbox, payload); err != nil {
		p.t.Fatal(err)
	}
	return func(outcome, detail string) {
		p.t.Helper()
		msg, nextErr := replies.NextMsg(4 * time.Second)
		if nextErr != nil {
			p.t.Errorf("notification %d: waiting for %s: %v", number, outcome, nextErr)
			p.fencePending()
			p.t.FailNow()
		}
		response, decodeErr := natswire.Decode[map[string]string](
			p.validator, contractsv1.NotificationSendResponseSchemaID, msg.Data,
		)
		if decodeErr != nil {
			p.t.Fatal(decodeErr)
		}
		data := response.Data
		if response.CausationID == nil || *response.CausationID != id ||
			response.CorrelationID != correlation || data["attempt_id"] != id {
			p.t.Fatalf("response identity mismatch for %s: %+v", id, response)
		}
		if data["outcome"] != outcome || (data["receipt"] != detail && data["reason_code"] != detail) {
			p.t.Errorf("notification %d: got %v, want %s/%s", number, data, outcome, detail)
		}
	}
}

// On a missing send reply, fence the next live retry without acknowledging startup.
func (p *bloodPeer) fencePending() {
	p.t.Helper()
	count, _, err := p.requests.Pending()
	if err != nil {
		p.t.Fatal(err)
	}
	for range count {
		p.next()
	}
	msg := p.next()
	if msg.Subject == p.route+".notification-destination.register" {
		p.reply(
			msg,
			contractsv1.NotificationRegistrationRequestSchemaID,
			contractsv1.NotificationRegistrationResponseSchemaID,
			`{"status":"rejected","reason_code":"stale_runtime"}`,
		)
		p.waitFenced()
		return
	}
	p.fenceHeartbeat(msg)
}
