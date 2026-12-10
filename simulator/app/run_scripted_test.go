//nolint:testpackage // Tests exercise the package-private shutdown ordering of runScriptedSession.
package simulator

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mholtzscher/hearth/sdk/adapter"
	"github.com/mholtzscher/hearth/sdk/adapter/adaptertest/scripted"
	simscripted "github.com/mholtzscher/hearth/simulator/scripted"
)

const (
	// sessionFailureWait bounds every synchronization point so a shutdown that
	// joins on the caller's context fails the test instead of hanging it.
	sessionFailureWait = 5 * time.Second
	// tickInterval keeps an Entity ticker busy while the Session fails.
	tickInterval = 20 * time.Millisecond
)

// fencingSession is a scriptedSession whose ServeCommands fails with a Session
// error while the caller's context stays live. The real SDK returns exactly
// this error when the Adapter runtime is fenced, so the fake reproduces the
// path that used to hang shutdown.
type fencingSession struct {
	mutex               sync.Mutex
	closed              bool
	publishedAfterClose bool
	publishCount        int
	entered             chan struct{}
	fence               chan struct{}
}

func newFencingSession() *fencingSession {
	return &fencingSession{
		entered: make(chan struct{}),
		fence:   make(chan struct{}),
	}
}

func (session *fencingSession) Register(
	_ context.Context,
	registration adapter.Registration,
) (adapter.Binding, error) {
	binding := adapter.Binding{BindingKey: registration.BindingKey}
	for _, entity := range registration.Entities {
		binding.Entities = append(binding.Entities, adapter.EntityBinding{
			Key:      entity.Key,
			EntityID: "ent_" + entity.Key,
		})
	}
	return binding, nil
}

func (*fencingSession) StartFunctionServer(
	context.Context,
	[]adapter.Function,
) (*adapter.FunctionServer, error) {
	return nil, errors.New("function server not configured in device-only fixture")
}

func (*fencingSession) StartNotificationServer(
	context.Context,
	adapter.NotificationHandler,
) (*adapter.NotificationServer, error) {
	return nil, errors.New("notification server not configured in device-only fixture")
}

func (*fencingSession) RegisterNotificationDestination(context.Context, string, string) (string, error) {
	return "", errors.New("notification destination not configured in device-only fixture")
}

func (session *fencingSession) ServeCommands(ctx context.Context, _ adapter.CommandHandler) error {
	close(session.entered)
	select {
	case <-session.fence:
		return adapter.ErrRuntimeFenced
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (session *fencingSession) Close() error {
	session.mutex.Lock()
	defer session.mutex.Unlock()
	session.closed = true
	return nil
}

func (session *fencingSession) SetHealth(context.Context, adapter.HealthReport) error {
	return nil
}

func (session *fencingSession) ReportEntityAvailability(
	context.Context,
	[]adapter.EntityAvailabilityReport,
) error {
	return nil
}

func (session *fencingSession) PublishObservation(
	_ context.Context,
	_ adapter.Observation,
) (adapter.ObservationID, error) {
	session.mutex.Lock()
	defer session.mutex.Unlock()
	session.publishCount++
	if session.closed {
		session.publishedAfterClose = true
	}
	return "obs_1", nil
}

func (session *fencingSession) PublishEntityEvent(
	_ context.Context,
	_ adapter.EntityEvent,
) (adapter.EntityEventID, error) {
	session.mutex.Lock()
	defer session.mutex.Unlock()
	if session.closed {
		session.publishedAfterClose = true
	}
	return "evt_1", nil
}

// isClosed reports whether the Session closed.
func (session *fencingSession) isClosed() bool {
	session.mutex.Lock()
	defer session.mutex.Unlock()
	return session.closed
}

// publishedAfterSessionClose reports whether any publication reached the
// Session after it closed. It must stay false: publishers stop before the
// Session closes.
func (session *fencingSession) publishedAfterSessionClose() bool {
	session.mutex.Lock()
	defer session.mutex.Unlock()
	return session.publishedAfterClose
}

// publishCount reports how many publications reached the Session. It must stop
// growing once runScriptedSession returns: the ticker workers are joined first.
func (session *fencingSession) publications() int {
	session.mutex.Lock()
	defer session.mutex.Unlock()
	return session.publishCount
}

// tickingPowerDevice is one Entity with a multi-value output series, so
// StartScripts runs an Entity ticker until it is stopped.
func tickingPowerDevice() scripted.DeviceSpec {
	return scripted.DeviceSpec{
		BindingKey: "simulated-light",
		Name:       "Simulated light",
		Kind:       "light",
		Entities: []scripted.EntitySpec{{
			Key:  "power",
			Name: "Power",
			Type: "hearth.power/v1",
			Support: map[string]any{
				"state":      map[string]any{},
				"operations": map[string]any{"set": map[string]any{}},
			},
			Initial: false,
			Outputs: &scripted.OutputsSpec{
				Interval: scripted.Duration(tickInterval),
				Values:   []any{true, false},
			},
		}},
	}
}

// waitForControlListening waits until the control channel answers on addr,
// proving the control worker is running before the Session fails.
func waitForControlListening(t *testing.T, addr string) {
	t.Helper()
	deadline := time.Now().Add(sessionFailureWait)
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", addr, 100*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("control channel never listened on %s", addr)
}

// runScriptedSessionUntilFenced runs one scripted process with a live caller
// context, waits for the control channel (when controlAddr is set) and Command
// serving to be active, then fails ServeCommands with a Session error. It
// bounds the wait after fencing so a shutdown that joins the worker loops on
// the caller's context fails the test instead of hanging it.
func runScriptedSessionUntilFenced(t *testing.T, controlAddr string) (*fencingSession, error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	session := newFencingSession()
	entry := ScriptedAdapterConfig{AdapterID: "simulator", Devices: []scripted.DeviceSpec{tickingPowerDevice()}}
	runErrors := make(chan error, 1)
	go func() {
		runErrors <- runScriptedSession(ctx, entry, session, slog.New(slog.DiscardHandler), controlAddr)
	}()
	if controlAddr != "" {
		waitForControlListening(t, controlAddr)
	}
	select {
	case <-session.entered:
	case <-time.After(sessionFailureWait):
		t.Fatal("runScriptedSession never reached ServeCommands")
	}
	if ctx.Err() != nil {
		t.Fatalf("caller context ended before fencing: %v", ctx.Err())
	}
	close(session.fence)
	select {
	case runErr := <-runErrors:
		return session, runErr
	case <-time.After(sessionFailureWait):
		t.Fatal("runScriptedSession did not return after the Session failed with a live caller context")
		return session, nil
	}
}

// This test protects startup failure when the configured function server cannot
// register. It fails if runScriptedSession reaches readiness or device
// registration after the function catalog was rejected.
func TestRunScriptedSessionReturnsFunctionStartFailure(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	session := newFencingSession()
	entry := ScriptedAdapterConfig{
		AdapterID: "simulator",
		Functions: []simscripted.FunctionSpec{{
			Key: "inspect", Description: "Inspect",
			InputSchema:  map[string]any{"type": "object"},
			OutputSchema: map[string]any{"type": "object"},
		}},
	}
	runErrors := make(chan error, 1)
	go func() {
		runErrors <- runScriptedSession(ctx, entry, session, slog.New(slog.DiscardHandler), "")
	}()
	select {
	case runErr := <-runErrors:
		if runErr == nil || !strings.Contains(runErr.Error(), "function server not configured") {
			t.Fatalf("runScriptedSession error = %v, want the function start failure", runErr)
		}
	case <-time.After(sessionFailureWait):
		t.Fatal("runScriptedSession kept starting after the function server failed")
	}
	if !session.isClosed() {
		t.Fatal("Session was not closed after the function start failure")
	}
}

// startupFunctionSession blocks StartFunctionServer on a real held handler, then
// reports a lost registration. It reproduces the SDK window where a handler is
// admitted before StartFunctionServer returns.
type startupFunctionSession struct {
	*fencingSession

	result chan adapter.FunctionResult
}

func (session *startupFunctionSession) StartFunctionServer(
	_ context.Context,
	functions []adapter.Function,
) (*adapter.FunctionServer, error) {
	if len(functions) != 1 {
		return nil, errors.New("unexpected function catalog")
	}
	go func() {
		session.result <- functions[0].Handler(
			context.Background(),
			adapter.FunctionRequest{InvocationID: "afi_startup"},
		)
	}()
	<-session.result
	return nil, errors.New("function registration lost")
}

// Cancellation during an ambiguous function registration must stop held handlers
// before StartFunctionServer joins them. Without the worker-context stop, this
// test blocks until the handler deadline.
func TestRunScriptedSessionStopsHeldFunctionDuringStartupCancellation(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		session := &startupFunctionSession{
			fencingSession: newFencingSession(),
			result:         make(chan adapter.FunctionResult, 1),
		}
		entry := ScriptedAdapterConfig{
			AdapterID: "simulator",
			Functions: []simscripted.FunctionSpec{{
				Key: "hold", Description: "Hold",
				InputSchema:  map[string]any{"type": "object"},
				OutputSchema: map[string]any{"type": "object"},
				Hold:         true,
			}},
		}
		runErrors := make(chan error, 1)
		go func() {
			runErrors <- runScriptedSession(ctx, entry, session, slog.New(slog.DiscardHandler), "")
		}()
		synctest.Wait()
		cancel()
		synctest.Wait()
		select {
		case runErr := <-runErrors:
			if runErr == nil || !strings.Contains(runErr.Error(), "function registration lost") {
				t.Fatalf("runScriptedSession error = %v, want the lost registration", runErr)
			}
		default:
			t.Fatal("runScriptedSession did not return after startup cancellation")
		}
	})
}

// This test protects the ticker-only path of the same failure: with no control
// channel, StartScripts must still be stopped before the Session closes, so an
// active ticker cannot keep runScriptedSession from returning.
func TestRunScriptedSessionReturnsSessionErrorWithTickerOnly(t *testing.T) {
	t.Parallel()
	session, runErr := runScriptedSessionUntilFenced(t, "")
	if !errors.Is(runErr, adapter.ErrRuntimeFenced) {
		t.Fatalf("runScriptedSession error = %v, want %v", runErr, adapter.ErrRuntimeFenced)
	}
	if !session.isClosed() {
		t.Fatal("Session was not closed after shutdown")
	}
	if session.publishedAfterSessionClose() {
		t.Fatal("publication reached the Session after it closed")
	}
}
