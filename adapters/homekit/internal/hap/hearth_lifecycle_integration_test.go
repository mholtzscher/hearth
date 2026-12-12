//go:build integration

package hap //nolint:testpackage // Exercises private server lifecycle hooks, listener, and connection registry.

import (
	"context"
	"errors"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/accessory"
	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/internal/dnssd"
)

type hearthResponder struct {
	service dnssd.Service
	started chan struct{}
	release chan struct{}
	stopped chan struct{}
	fail    error
}

func (r *hearthResponder) Add(service dnssd.Service) (dnssd.ServiceHandle, error) {
	r.service = service
	return r, nil
}
func (r *hearthResponder) Service() dnssd.Service { return r.service }
func (r *hearthResponder) UpdateText(text map[string]string, _ dnssd.Responder) {
	r.service.Text = text
}
func (r *hearthResponder) Remove(dnssd.ServiceHandle)            {}
func (r *hearthResponder) Close()                                {}
func (r *hearthResponder) Debug(context.Context, dnssd.ReadFunc) {}
func (r *hearthResponder) Respond(ctx context.Context) error {
	return r.RespondReady(ctx, func() {})
}
func (r *hearthResponder) RespondReady(ctx context.Context, ready func()) error {
	defer close(r.stopped)
	close(r.started)
	select {
	case <-r.release:
	case <-ctx.Done():
		return ctx.Err()
	}
	if r.fail != nil {
		return r.fail
	}
	ready()
	<-ctx.Done()
	return ctx.Err()
}

func hearthWait(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for lifecycle")
	}
}

func dialHearth(t *testing.T, addr string) net.Conn {
	t.Helper()
	dialer := net.Dialer{Timeout: time.Second}
	client, err := dialer.DialContext(t.Context(), "tcp", addr)
	if err != nil {
		t.Fatalf("listener %s not reachable: %v", addr, err)
	}
	return client
}

func TestHearthClosedConnectionLeavesNotificationRegistry(t *testing.T) {
	t.Parallel()

	s, err := NewServer(NewMemStore(), accessory.NewOutlet(accessory.Info{Name: "Registry test"}).A)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	accepted := make(chan struct{}, 1)
	closed := make(chan struct{}, 1)
	s.ss.ConnState = func(c net.Conn, state http.ConnState) {
		s.connStateEvent(c, state)
		switch state {
		case http.StateNew:
			accepted <- struct{}{}
		case http.StateClosed:
			closed <- struct{}{}
		case http.StateActive, http.StateIdle, http.StateHijacked:
			return
		}
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = s.ss.Serve(&listener{ln})
	}()
	defer func() {
		_ = s.ss.Close()
		hearthWait(t, done)
	}()
	for range 2 {
		client := dialHearth(t, ln.Addr().String())
		addr := client.LocalAddr().String()
		hearthWait(t, accepted)
		registered := s.conns()[addr] != nil
		_ = client.Close()
		hearthWait(t, closed)
		if !registered || s.conns()[addr] != nil {
			t.Errorf("connection %s: registered when accepted=%t, still registered after close=%t",
				addr, registered, s.conns()[addr] != nil)
		}
	}
}

func TestHearthReusedPeerAddressClearsSessionOnReplacementAndLateClose(t *testing.T) {
	t.Parallel()

	s, err := NewServer(NewMemStore(), accessory.NewOutlet(accessory.Info{Name: "Registry test"}).A)
	if err != nil {
		t.Fatal(err)
	}
	// Both pipe endpoints report the same remote address.
	left, right := net.Pipe()
	defer left.Close()
	defer right.Close()
	old, replacement := newConn(left), newConn(right)
	addr := old.RemoteAddr().String()
	s.connStateEvent(old, http.StateNew)
	s.setSession(addr, &session{})
	s.connStateEvent(replacement, http.StateNew)
	if _, ok := s.sessions()[addr]; ok {
		t.Error("replacement inherited the old session")
	}

	s.setSession(addr, &session{})
	s.connStateEvent(old, http.StateClosed)
	if _, ok := s.sessions()[addr]; ok {
		t.Error("late close left a session at the reused address")
	}
	if s.getConn(addr) != replacement {
		t.Error("late close removed the replacement connection")
	}
}

func TestHearthReadinessAndEarlyServeFailure(t *testing.T) {
	t.Parallel()

	for _, fail := range []bool{false, true} {
		name := "early serve failure"
		if fail {
			name = "registration failure"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			testHearthServeFailure(t, fail)
		})
	}
}

func testHearthServeFailure(t *testing.T, fail bool) {
	t.Helper()
	r := &hearthResponder{
		started: make(chan struct{}),
		release: make(chan struct{}),
		stopped: make(chan struct{}),
	}
	failure := errors.New("advertisement failed")
	if fail {
		r.fail = failure
	}
	s, err := NewServer(NewMemStore(), accessory.NewOutlet(accessory.Info{Name: "ABC"}).A)
	if err != nil {
		t.Fatal(err)
	}
	s.Addr = "127.0.0.1:0"
	s.newResponder = func() (dnssd.Responder, error) { return r, nil }
	ready := make(chan struct{})
	s.Ready = func() { close(ready) }
	result := make(chan error, 1)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() { result <- s.ListenAndServe(ctx) }()
	hearthWait(t, r.started)
	select {
	case <-ready:
		t.Fatal("ready before registration")
	default:
	}
	addr := s.ln.Addr().String()
	close(r.release)
	if !fail {
		hearthWait(t, ready)
		if closeErr := s.ln.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
	}
	select {
	case serveErr := <-result:
		if serveErr == nil || (fail && !errors.Is(serveErr, failure)) {
			t.Fatalf("serve error = %v", serveErr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not return without context cancellation")
	}
	hearthWait(t, r.stopped)
	if fail {
		select {
		case <-ready:
			t.Fatal("ready despite registration failure")
		default:
		}
	}
	ln, err := new(net.ListenConfig).Listen(t.Context(), "tcp", addr)
	if err != nil {
		t.Fatalf("listener leaked: %v", err)
	}
	ln.Close()
}

func TestHearthRealResponderLifecycle(t *testing.T) {
	t.Parallel()

	s, err := NewServer(NewMemStore(), accessory.NewOutlet(accessory.Info{Name: "HearthTest"}).A)
	if err != nil {
		t.Fatal(err)
	}
	s.Addr = "127.0.0.1:0"
	ready := make(chan struct{})
	s.Ready = func() { close(ready) }
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- s.ListenAndServe(ctx) }()
	select {
	case <-ready:
	case serveErr := <-result:
		t.Fatalf("startup failed: %v", serveErr)
	case <-time.After(15 * time.Second):
		t.Fatal("registration did not complete")
	}
	conn := dialHearth(t, s.ln.Addr().String())
	conn.Close()
	cancel()
	select {
	case <-result:
	case <-time.After(10 * time.Second):
		t.Fatal("server did not stop")
	}
}
