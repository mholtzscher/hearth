//go:build integration

package whatsapp_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"testing"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"
	natsgo "github.com/nats-io/nats.go"

	"github.com/mholtzscher/hearth/internal/platform/nats/natstest"
	contractsv1 "github.com/mholtzscher/hearth/sdk/contracts/v1"
	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
	"github.com/mholtzscher/hearth/tests/journeys/internal/bloodtest"
)

func TestBloodSessionRetriesClaimAndHeartbeatThenReconnectsAndStopsWhenFenced(t *testing.T) {
	t.Parallel()
	p := startBloodPeer(t, http.NotFoundHandler(), true)
	p.accept(p.heartbeat())

	// Drop a renewal ACK across the one-second request timeout.
	lost := p.heartbeat()
	renewal := p.heartbeat()
	if !bytes.Equal(lost.Data, renewal.Data) {
		t.Fatalf("heartbeat retry changed envelope: %s -> %s", lost.Data, renewal.Data)
	}
	p.accept(renewal)

	// A fresh renewal proves recovery. Disconnect while its reply is outstanding.
	inFlight := p.heartbeat()
	if bytes.Equal(inFlight.Data, renewal.Data) {
		t.Fatal("adapter repeated an acknowledged heartbeat")
	}
	disconnectBloodAdapter(t, p.broker, p.core)
	p.accept(p.heartbeat())
	p.fence()
	if accepted, rejected := p.provider.Connections(); accepted != 0 || rejected != 0 {
		t.Errorf("unexpected provider connections: %d accepted, %d rejected", accepted, rejected)
	}

	// Let the broker consume the child's final writes before inspecting the queue.
	deadline := time.After(2 * time.Second)
	for p.broker.NumClients() != 1 {
		select {
		case <-deadline:
			t.Fatal("adapter still connected after exit")
		case <-time.After(10 * time.Millisecond):
		}
	}
	if err := p.core.FlushTimeout(time.Second); err != nil {
		t.Fatal(err)
	}
	if count, _, pendingErr := p.requests.Pending(); pendingErr != nil || count != 0 {
		t.Fatalf("unexpected requests after fencing (including stale release): %d, %v", count, pendingErr)
	}
}

type bloodPeer struct {
	t         *testing.T
	broker    *natsserver.Server
	core      *natsgo.Conn
	requests  *natsgo.Subscription
	validator *contractsv1.Validator
	proc      *bloodtest.Process
	provider  *bloodtest.Provider
	deadline  time.Time
	route     string
	sequence  int
}

func startBloodPeer(t *testing.T, handler http.Handler, loseClaim bool) *bloodPeer {
	t.Helper()
	binary := bloodtest.Binary(t, "HEARTH_BLOOD_WHATSAPP")
	validator, err := contractsv1.Compile()
	if err != nil {
		t.Fatal(err)
	}
	broker := natstest.StartPlainServer(t)
	core, err := natsgo.Connect(broker.ClientURL(), natsgo.NoEcho())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(core.Close)
	requests, err := core.SubscribeSync("hearth.v1.adapter.whatsapp-blood.>")
	if err != nil {
		t.Fatal(err)
	}
	if err = core.FlushTimeout(time.Second); err != nil {
		t.Fatal(err)
	}
	provider := bloodtest.NewProvider(t, bloodHost, handler)
	proc := startBloodAdapter(t, binary, broker.ClientURL(), provider)
	p := &bloodPeer{
		t: t, broker: broker, core: core, requests: requests, validator: validator, proc: proc,
		provider: provider, deadline: time.Now().Add(35 * time.Second),
	}
	first := p.next()
	claim, err := natswire.Decode[struct {
		RuntimeID string `json:"runtime_id"`
	}](validator, contractsv1.AdapterClaimRequestSchemaID, first.Data)
	if err != nil {
		t.Fatal(err)
	}
	if first.Subject != "hearth.v1.adapter.whatsapp-blood.claim" {
		t.Fatalf("unexpected claim subject: %s", first.Subject)
	}
	p.route = "hearth.v1.adapter.whatsapp-blood.runtime." + claim.Data.RuntimeID
	if loseClaim {
		first = p.retry(first)
	}
	p.reply(first, contractsv1.AdapterClaimRequestSchemaID, contractsv1.AdapterClaimResponseSchemaID,
		`{"status":"accepted"}`)
	return p
}

func (p *bloodPeer) next() *natsgo.Msg {
	p.t.Helper()
	msg, err := p.requests.NextMsg(min(10*time.Second, time.Until(p.deadline)))
	if err != nil {
		p.t.Fatal(err)
	}
	return msg
}

func (p *bloodPeer) retry(first *natsgo.Msg) *natsgo.Msg {
	p.t.Helper()
	retry := p.next()
	if retry.Subject != first.Subject || !bytes.Equal(first.Data, retry.Data) {
		p.t.Fatalf("%s changed subject or envelope on retry: %s -> %s", first.Subject, first.Data, retry.Data)
	}
	return retry
}

func (p *bloodPeer) reply(msg *natsgo.Msg, requestSchema, responseSchema, data string) {
	p.t.Helper()
	request, err := natswire.Decode[json.RawMessage](p.validator, requestSchema, msg.Data)
	if err != nil {
		p.t.Fatal(err)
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

func (p *bloodPeer) register(msg *natsgo.Msg) {
	p.t.Helper()
	p.reply(
		msg,
		contractsv1.NotificationRegistrationRequestSchemaID,
		contractsv1.NotificationRegistrationResponseSchemaID,
		`{"status":"accepted","destination_id":"ndst_018f0000-0000-7000-8000-000000000001"}`,
	)
}

func (p *bloodPeer) heartbeat() *natsgo.Msg {
	p.t.Helper()
	for {
		msg := p.next()
		switch msg.Subject {
		case p.route + ".notification-destination.register":
			p.register(msg)
		case p.route + ".heartbeat":
			return msg
		default:
			p.t.Fatalf("unexpected adapter request: %s", msg.Subject)
		}
	}
}

func (p *bloodPeer) accept(msg *natsgo.Msg) {
	p.t.Helper()
	expiry := time.Now().UTC().Add(time.Minute).Format(time.RFC3339Nano)
	p.reply(msg, contractsv1.AdapterHeartbeatRequestSchemaID, contractsv1.AdapterHeartbeatResponseSchemaID,
		`{"status":"accepted","lease_expires_at":"`+expiry+`"}`)
}

func (p *bloodPeer) fence() {
	p.t.Helper()
	p.fenceHeartbeat(p.heartbeat())
}

func (p *bloodPeer) fenceHeartbeat(msg *natsgo.Msg) {
	p.t.Helper()
	p.reply(msg, contractsv1.AdapterHeartbeatRequestSchemaID, contractsv1.AdapterHeartbeatResponseSchemaID,
		`{"status":"rejected","error":{"code":"runtime_fenced","message":"runtime replaced"}}`)
	p.waitFenced()
}

func (p *bloodPeer) waitFenced() {
	p.t.Helper()
	output, err := p.proc.Wait(p.t)
	var exit *exec.ExitError
	if !errors.As(err, &exit) || !exit.Exited() {
		p.t.Fatalf("expected unsuccessful exit after fencing, got %v: %s", err, output)
	}
}

func disconnectBloodAdapter(t *testing.T, broker *natsserver.Server, core *natsgo.Conn) {
	t.Helper()
	coreID, err := core.GetClientID()
	if err != nil {
		t.Fatal(err)
	}
	clients, err := broker.Connz(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(clients.Conns) != 2 {
		t.Fatalf("expected only Core and adapter, got %d clients", len(clients.Conns))
	}
	for _, client := range clients.Conns {
		if client.Cid != coreID {
			if err = broker.DisconnectClientByID(client.Cid); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	t.Fatal("adapter connection missing")
}
