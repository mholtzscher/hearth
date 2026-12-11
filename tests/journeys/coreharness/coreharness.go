//go:build integration || e2e

// Package coreharness starts production Hearth Core for journey tests and
// provides the generic HTTP and MCP request helpers those journeys share.
//
// A journey builds a [hearthd.Config] with [Config], starts Core with [Start],
// and drives it through the public HTTP and MCP surfaces using [Core.Address],
// [HTTPClient], [FunctionNetworkRequest], or [ConnectAutomationFunctionsMCP].
// [Start] waits for Core's own readiness verdict, so callers never race startup,
// and registers cleanup that cancels and joins Core.
package coreharness

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"

	"github.com/mholtzscher/hearth/internal/app/hearthd"
	"github.com/mholtzscher/hearth/internal/platform/db/dbtest"
	"github.com/mholtzscher/hearth/internal/platform/nats/natstest"
)

const (
	// pollInterval is the pause between condition checks while waiting out
	// asynchronous startup or shutdown.
	pollInterval = 10 * time.Millisecond
	// readinessTimeout bounds Core startup, which must open SQLite, connect to
	// NATS, and start both durable consumers before it reports ready. It
	// preserves the longest previous startup wait, the 30s that
	// waitForCoreHealthz allowed in internal/app/hearthd.
	readinessTimeout = 30 * time.Second
	// joinTimeout bounds Core shutdown, which drains admitted work.
	joinTimeout = 20 * time.Second
	// readyzPath is Core's readiness endpoint.
	readyzPath = "/readyz"
)

// Core is one running production Core process serving HTTP and MCP on a
// loopback listener reserved by [Start].
type Core struct {
	// Address is the loopback host:port Core serves HTTP and MCP on.
	Address string

	stop       context.CancelFunc
	done       chan struct{}
	reportOnce sync.Once
	err        error
}

// Start starts production Core on a fresh loopback listener and returns once
// Core reports ready. It replaces config.HTTPAddr with the reserved address and
// fails the test when Core exits before readiness. Cleanup cancels the run and
// joins it, reporting a non-nil shutdown error or a join timeout.
func Start(t *testing.T, config hearthd.Config) *Core {
	t.Helper()
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen for Core: %v", err)
	}
	address := listener.Addr().String()
	config.HTTPAddr = address
	ctx, stop := context.WithCancel(t.Context())
	core := &Core{Address: address, stop: stop, done: make(chan struct{})}
	go func() {
		core.err = hearthd.RunOnListener(ctx, config, slog.New(slog.DiscardHandler), listener)
		close(core.done)
	}()
	t.Cleanup(func() { core.Stop(t) })
	if readyErr := core.waitReady(t, HTTPClient(t)); readyErr != nil {
		// Cancel before failing so cleanup joins a stopping Core rather than
		// adding a second long wait to a startup that never became ready.
		core.Cancel()
		t.Fatal(readyErr)
	}
	return core
}

// Stop requests shutdown and waits for Core to return, failing the test when
// the run reports an error or does not join within [joinTimeout]. Repeated
// calls are safe, so a journey may stop Core mid-test and cleanup repeats it.
// The first call reports the join outcome; later calls cancel and return
// immediately without waiting again.
func (core *Core) Stop(t *testing.T) {
	t.Helper()
	core.Cancel()
	core.reportOnce.Do(func() {
		select {
		case <-core.done:
			if err := core.Err(); err != nil {
				t.Errorf("Core shutdown: %v", err)
			}
		case <-time.After(joinTimeout):
			t.Errorf("Core did not join admitted work within %s", joinTimeout)
		}
	})
}

// Cancel requests shutdown without waiting. Pair it with [Core.Done] to observe
// in-flight work draining, then with [Core.Stop] to join.
func (core *Core) Cancel() {
	core.stop()
}

// Done closes when Core returns, after which [Core.Err] reports why.
func (core *Core) Done() <-chan struct{} {
	return core.done
}

// Err reports the error Core returned, or nil after a clean shutdown. It is
// only meaningful once [Core.Done] is closed.
func (core *Core) Err() error {
	return core.err
}

// waitReady polls /readyz until Core reports its own readiness verdict. A
// refused connection is expected until Core binds, and an early exit is a
// startup failure rather than a retry signal. It returns the failure so [Start]
// can cancel Core before reporting it.
func (core *Core) waitReady(t *testing.T, client *http.Client) error {
	t.Helper()
	return eventuallyWithin(readinessTimeout, func() (bool, error) {
		select {
		case <-core.done:
			return false, errors.Join(errors.New("Core exited before readiness"), core.Err())
		default:
		}
		request, err := http.NewRequestWithContext(
			t.Context(), http.MethodGet, "http://"+core.Address+readyzPath, nil,
		)
		if err != nil {
			return false, err
		}
		response, err := client.Do(request)
		if err != nil {
			// A refused connection is expected until Core binds and serves.
			return false, nil
		}
		defer func() { _ = response.Body.Close() }()
		_, _ = io.Copy(io.Discard, response.Body)
		return response.StatusCode == http.StatusOK, nil
	})
}

// Config returns the Core configuration most journeys share: UTC household
// time, a freshly migrated database, the default agent settings, and natsURL.
// [Start] replaces HTTPAddr. Journeys that restart Core keep one SQLitePath, and
// a journey that asserts production migration startup sets its own path.
func Config(t *testing.T, natsURL string) hearthd.Config {
	t.Helper()
	return hearthd.Config{
		HouseholdTimezone: "UTC",
		NATSURL:           natsURL,
		SQLitePath:        dbtest.MigratedPath(t),
		Agent:             AgentConfig(),
	}
}

// AgentConfig returns the agent's default non-secret settings, which Core
// requires at startup. Journeys never reach a model provider; the synthetic
// credential comes from the provider's environment variable.
func AgentConfig() hearthd.AgentConfig {
	return hearthd.NormalizeConfig(hearthd.Config{}).Agent
}

// StartNATS starts an isolated file-backed JetStream server on loopback and
// registers its shutdown with the test's cleanup.
func StartNATS(t *testing.T) *natsserver.Server {
	t.Helper()
	return natstest.StartServer(t)
}

// HTTPClient returns a client that never pools or reuses a connection, so a
// lingering client socket cannot decide Core's shutdown evidence. Cleanup
// closes its idle connections.
func HTTPClient(t *testing.T) *http.Client {
	t.Helper()
	transport := &http.Transport{DisableKeepAlives: true}
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Transport: transport}
}

// Eventually polls condition until it reports true, failing the test when the
// condition returns an error or timeout elapses. It is the harness's one wait
// primitive for signals Core exposes only through HTTP or the broker.
func Eventually(t *testing.T, timeout time.Duration, condition func() (bool, error)) {
	t.Helper()
	if err := eventuallyWithin(timeout, condition); err != nil {
		t.Fatal(err)
	}
}

// eventuallyWithin is [Eventually] without the test failure, so a caller such as
// readiness can react to the failure before reporting it.
func eventuallyWithin(timeout time.Duration, condition func() (bool, error)) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		matched, err := condition()
		if err != nil {
			return err
		}
		if matched {
			return nil
		}
		time.Sleep(pollInterval)
	}
	matched, err := condition()
	if err != nil {
		return err
	}
	if !matched {
		return fmt.Errorf("condition never held within %s", timeout)
	}
	return nil
}
