//go:build integration

package homekit //nolint:testpackage // Exercises the Session owner against the SDK wire contract.

import (
	"sync/atomic"
	"testing"
	"time"

	natsgo "github.com/nats-io/nats.go"

	contractsv1 "github.com/mholtzscher/hearth/sdk/contracts/v1"
	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
)

const sessionPeerReplyID = "rep_01890f47-7a6b-7c4d-8e9f-0123456789ab"

type sessionClaim struct {
	AdapterID, RuntimeID, SoftwareName, SoftwareVersion string
}

type sessionPeer struct {
	conn      *natsgo.Conn
	validator *contractsv1.Validator
	claims    chan sessionClaim
	releases  chan string
	claimed   atomic.Bool
}

type sessionClaimRequest struct {
	AdapterID       string `json:"adapter_id"`
	RuntimeID       string `json:"runtime_id"`
	SoftwareName    string `json:"software_name"`
	SoftwareVersion string `json:"software_version"`
}

type sessionStatusResponse struct {
	Status string `json:"status"`
}

type sessionHeartbeatResponse struct {
	Status         string `json:"status"`
	LeaseExpiresAt string `json:"lease_expires_at,omitempty"`
}

// startSessionPeer answers the SDK Session lifecycle protocol and records the
// claim and release identities the HomeKit Session must report.
func startSessionPeer(t *testing.T, natsURL string) *sessionPeer {
	t.Helper()
	conn, err := natsgo.Connect(natsURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(conn.Close)
	validator, err := contractsv1.Compile()
	if err != nil {
		t.Fatal(err)
	}
	peer := &sessionPeer{
		conn: conn, validator: validator,
		claims: make(chan sessionClaim, 1), releases: make(chan string, 1),
	}
	if _, err = conn.Subscribe(natswire.AdapterClaimWildcard(), func(message *natsgo.Msg) {
		request, decodeErr := natswire.Decode[sessionClaimRequest](
			validator, contractsv1.AdapterClaimRequestSchemaID, message.Data,
		)
		if decodeErr != nil {
			t.Errorf("decode Adapter claim: %v", decodeErr)
			return
		}
		route, routeErr := natswire.ParseAdapterClaimSubject(message.Subject)
		if routeErr != nil || route.AdapterID != request.Data.AdapterID {
			t.Errorf("Adapter claim route %q does not match %q", message.Subject, request.Data.AdapterID)
			return
		}
		peer.claimed.Store(true)
		peer.claims <- sessionClaim{
			AdapterID: route.AdapterID, RuntimeID: request.Data.RuntimeID,
			SoftwareName: request.Data.SoftwareName, SoftwareVersion: request.Data.SoftwareVersion,
		}
		peer.respond(t, message, contractsv1.AdapterClaimResponseSchemaID,
			request.ID, request.CorrelationID, sessionStatusResponse{Status: "accepted"})
	}); err != nil {
		t.Fatal(err)
	}
	if _, err = conn.Subscribe(natswire.AdapterHeartbeatWildcard(), func(message *natsgo.Msg) {
		request, decodeErr := natswire.Decode[struct{}](
			validator, contractsv1.AdapterHeartbeatRequestSchemaID, message.Data,
		)
		if decodeErr != nil {
			t.Errorf("decode Adapter heartbeat: %v", decodeErr)
			return
		}
		peer.respond(t, message, contractsv1.AdapterHeartbeatResponseSchemaID,
			request.ID, request.CorrelationID, sessionHeartbeatResponse{
				Status:         "accepted",
				LeaseExpiresAt: time.Now().UTC().Add(30 * time.Second).Format(time.RFC3339Nano),
			})
	}); err != nil {
		t.Fatal(err)
	}
	if _, err = conn.Subscribe(natswire.AdapterReleaseWildcard(), func(message *natsgo.Msg) {
		request, decodeErr := natswire.Decode[struct{}](
			validator, contractsv1.AdapterReleaseRequestSchemaID, message.Data,
		)
		if decodeErr != nil {
			t.Errorf("decode Adapter release: %v", decodeErr)
			return
		}
		route, routeErr := natswire.ParseAdapterReleaseSubject(message.Subject)
		if routeErr != nil {
			t.Errorf("parse Adapter release route %q: %v", message.Subject, routeErr)
			return
		}
		peer.releases <- route.RuntimeID
		peer.respond(t, message, contractsv1.AdapterReleaseResponseSchemaID,
			request.ID, request.CorrelationID, sessionStatusResponse{Status: "accepted"})
	}); err != nil {
		t.Fatal(err)
	}
	if err = conn.Flush(); err != nil {
		t.Fatal(err)
	}
	return peer
}

func (peer *sessionPeer) respond(
	t *testing.T,
	message *natsgo.Msg,
	schemaID, requestID, correlationID string,
	data any,
) {
	t.Helper()
	if message.Reply == "" {
		t.Errorf("Adapter request %s has no reply subject", message.Subject)
		return
	}
	payload, err := natswire.Encode(peer.validator, schemaID, natswire.Envelope[any]{
		ID: sessionPeerReplyID, Schema: schemaID,
		EmittedAt:     time.Now().UTC().Format(time.RFC3339Nano),
		CorrelationID: correlationID, CausationID: &requestID, Data: data,
	})
	if err != nil {
		t.Errorf("encode Adapter response: %v", err)
		return
	}
	if err = peer.conn.Publish(message.Reply, payload); err != nil {
		t.Errorf("publish Adapter response: %v", err)
	}
}

func (peer *sessionPeer) awaitClaim(t *testing.T) sessionClaim {
	t.Helper()
	select {
	case claim := <-peer.claims:
		return claim
	case <-time.After(5 * time.Second):
		t.Fatal("Adapter Run did not claim a Session")
		return sessionClaim{}
	}
}

func (peer *sessionPeer) awaitRelease(t *testing.T) string {
	t.Helper()
	select {
	case runtimeID := <-peer.releases:
		return runtimeID
	case <-time.After(5 * time.Second):
		t.Fatal("Adapter Run did not release the Session")
		return ""
	}
}
