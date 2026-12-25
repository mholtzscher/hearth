//go:build integration

package whatsapp_test

import (
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
	"github.com/mholtzscher/hearth/tests/journeys/internal/bloodtest"
)

func TestBloodWhatsAppReconnectAfterLostReply(t *testing.T) {
	binary := bloodtest.Binary(t, "HEARTH_BLOOD_WHATSAPP")
	t.Setenv("HEARTH_OPENAI_API_KEY", "synthetic-unused-model-key")
	api, broker := startBloodCore(t)
	registrations := observeBloodSubject(t, broker, natswire.NotificationRegistrationWildcard())
	beats := observeBloodSubject(t, broker, natswire.AdapterHeartbeatWildcard())
	admitted, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	provider := bloodtest.NewProvider(t, bloodHost, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		checkWhatsAppRequest(t, r)
		w.Header().Set("Content-Type", "application/json")
		switch calls.Add(1) {
		case 1:
			close(admitted)
			select {
			case <-release:
			case <-r.Context().Done():
				t.Error("first POST canceled before provider response")
				return
			}
			_, _ = io.WriteString(w, `{"messages":[{"id":"wamid.lost"}]}`)
		case 2:
			_, _ = io.WriteString(w, `{"messages":[{"id":"wamid.fresh"}]}`)
		default:
			t.Error("replayed provider POST")
		}
	}))

	listener := adapterListener(t, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	process := startBloodAdapter(t, binary, "nats://"+listener.Addr().String(), provider)
	disconnect := forwardAdapter(t, listener, broker)
	id := api.waitDestination(t, registrations)
	first, err := beats.NextMsg(6 * time.Second)
	if err != nil {
		t.Fatal(err)
	}
	join := api.beginSend(t, id)
	select {
	case <-admitted:
	case <-time.After(5 * time.Second):
		t.Fatal("first POST never reached provider")
	}
	disconnect()
	// A redial proves the adapter saw EOF. Refuse further connections
	// until Core times out, leaving the broker and Core undisturbed.
	retry := acceptAdapter(t, listener)
	_ = listener.Close()
	_ = retry.Close()
	close(release)
	lost := join()
	if lost.Status != "unknown" || lost.Reason != "outcome_timeout" || lost.Receipt != "" || calls.Load() != 1 {
		t.Fatalf("lost reply: %+v, POSTs: %d", lost, calls.Load())
	}
	api.checkHistory(t, lost)
	// Subscribe during the outage so a buffered pre-disconnect heartbeat
	// cannot count as renewal by the original runtime.
	previous := api.waitRuntime(t, "online", "")
	renewed := observeBloodSubject(t, broker, first.Subject)
	forwardAdapter(t, adapterListener(t, listener.Addr().(*net.TCPAddr)), broker)
	if _, err = renewed.NextMsg(5 * time.Second); err != nil {
		t.Fatalf("waiting for heartbeat from %s after reconnect: %v", first.Subject, err)
	}
	api.waitRuntime(t, "online", previous)
	fresh := api.send(t, id)
	process.Stop(t)
	if fresh.Status != "accepted" || fresh.Receipt != "wamid.fresh" || calls.Load() != 2 {
		t.Fatalf("fresh send: %+v, POSTs: %d", fresh, calls.Load())
	}
	api.checkHistory(t, lost, fresh)
}

func adapterListener(t *testing.T, addr *net.TCPAddr) *net.TCPListener {
	t.Helper()
	listener, err := net.ListenTCP("tcp4", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	return listener
}

func acceptAdapter(t *testing.T, listener *net.TCPListener) net.Conn {
	t.Helper()
	if err := listener.SetDeadline(time.Now().Add(4 * time.Second)); err != nil {
		t.Fatal(err)
	}
	client, err := listener.Accept()
	if err != nil {
		t.Fatalf("waiting for adapter NATS connection: %v", err)
	}
	return client
}

func forwardAdapter(t *testing.T, listener *net.TCPListener, broker string) func() {
	t.Helper()
	client := acceptAdapter(t, listener)
	upstream, err := net.DialTimeout("tcp", strings.TrimPrefix(broker, "nats://"), time.Second)
	if err != nil {
		_ = client.Close()
		t.Fatal(err)
	}
	var workers sync.WaitGroup
	workers.Go(func() { _, _ = io.Copy(client, upstream) })
	workers.Go(func() { _, _ = io.Copy(upstream, client) })
	stop := sync.OnceFunc(func() {
		_ = client.Close()
		_ = upstream.Close()
		workers.Wait()
	})
	t.Cleanup(stop)
	return stop
}
