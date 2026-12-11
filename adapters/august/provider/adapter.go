package august

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel/attribute"

	"github.com/mholtzscher/hearth/internal/process/lifecycle"
	"github.com/mholtzscher/hearth/sdk/adapter"
)

const (
	reasonPrefix        = "adapter.hearth-adapter-august."
	pollTriggerInitial  = "initial"
	pollTriggerSchedule = "schedule"
	pollTriggerRefresh  = "refresh"
	sdkFailureCode      = "sdk_failed"
)

// Session is the registration and evidence capability consumed by this Adapter.
type Session interface {
	Register(context.Context, adapter.Registration) (adapter.Binding, error)
	ListOwnedMappings(context.Context, adapter.OwnedMappingPageRequest) (adapter.OwnedMappingPage, error)
	SetHealth(context.Context, adapter.HealthReport) error
	ReportEntityAvailability(context.Context, []adapter.EntityAvailabilityReport) error
	PublishObservation(context.Context, adapter.Observation) (adapter.ObservationID, error)
}

// Adapter has one Run owner. Each physical lock has an independent evidence gate.
type Adapter struct {
	session         Session
	client          *client
	logger          *slog.Logger
	config          Config
	admission       *lifecycle.AdmissionGroup
	devices         map[string]*deviceRuntime // Membership is owned by Run, never the push reader.
	lastInventory   time.Time
	forceInventory  atomic.Bool   // Authentication failures require a complete account check on the next scheduled cycle.
	needsAssessment atomic.Uint64 // A changed generation requires another unavailable assessment after account recovery.
	healthMu        sync.Mutex    // Orders account assessments, never route lookup or Device work.
	healthFailures  atomic.Uint64
}

type deviceRuntime struct {
	gate             chan struct{}
	pushTarget       atomic.Pointer[pushTarget]
	config           *BindingConfig // Nil for a previously owned, now unconfigured binding.
	entry            *inventoryEntry
	online           bool
	channel          string
	pushRecoveryUsed bool // Coalesce recovery-triggering push until the next scheduled acquisition.
	ids              map[string]string
	fields           map[string]*fieldRuntime
}

type fieldRuntime struct {
	available bool
	source    *time.Time
	value     string // Canonical JSON of the last successfully published field, for equal-time conflicts.
}

func newDeviceRuntime() *deviceRuntime {
	return &deviceRuntime{
		gate:   make(chan struct{}, 1),
		ids:    make(map[string]string),
		fields: make(map[string]*fieldRuntime),
	}
}

func New(session Session, config Config, credentials Credentials, transport http.RoundTripper,
	logger *slog.Logger) (*Adapter, error) {
	if session == nil {
		return nil, errors.New("august Session is required")
	}
	provider, err := newClient(config, credentials, transport)
	if err != nil {
		return nil, err
	}
	for _, binding := range provider.config.Bindings {
		if binding.CommandsEnabled {
			return nil, errors.New("august commands require the uncompleted live evidence gate")
		}
	}
	if logger == nil {
		logger = slog.Default()
	}
	a := &Adapter{
		session:   session,
		client:    provider,
		config:    provider.config,
		logger:    logger.With(slog.String("component", "august")),
		admission: lifecycle.NewAdmissionGroup(),
		devices:   make(map[string]*deviceRuntime),
	}
	for _, binding := range provider.config.Bindings {
		runtime := newDeviceRuntime()
		runtime.config = &binding
		a.devices[binding.BindingKey] = runtime
	}
	a.needsAssessment.Store(1)
	return a, nil
}

// HandleCommand cannot dispatch while D4/D5 remain uncompleted. Monitoring never installs a set handler.
func (a *Adapter) HandleCommand(_ context.Context, _ adapter.Command, responder adapter.Responder) error {
	reservation, ok := a.admission.TryAcquire()
	if !ok {
		return responder.RejectUnavailable("August Adapter is stopping")
	}
	defer reservation.Release()
	return responder.RejectUnavailable("August lock commands are not enabled")
}

func (a *Adapter) CloseCommands(ctx context.Context) error {
	a.admission.CloseAdmission()
	return a.admission.Wait(ctx)
}

// cycle runs one acquisition without catch-up. Failed inventory is never omission evidence.
func (a *Adapter) cycle(ctx context.Context, trigger string, refresh bool) (bool, error) {
	ctx, span := adapter.StartCycle(ctx, "adapter.poll", attribute.String("hearth.poll.trigger", trigger))
	var published atomic.Int64
	failure := ""
	defer func() {
		span.SetAttributes(attribute.Int("hearth.poll.observations", int(published.Load())))
		// A throttle, an expired session, or a rejected request is an expected
		// provider response, not a fault the operator must act on.
		adapter.FinishCycle(ctx, span, failure,
			codeThrottled, codeExpired, codeAuthRejected, codeRejected)
	}()
	refresh = a.forceInventory.Swap(false) || refresh
	if refresh || a.lastInventory.IsZero() || time.Since(a.lastInventory) >= a.config.InventoryInterval {
		complete, code, err := a.refreshInventory(ctx)
		if !complete || err != nil {
			failure = code
			return complete, err
		}
		refresh = true
	}
	type deviceOutcome struct {
		published int
		failure   string
		err       error
	}
	var workers sync.WaitGroup
	outcomes := make(chan deviceOutcome, len(a.devices))
	for _, runtime := range a.devices {
		workers.Go(func() {
			count, code, err := a.pollDevice(ctx, runtime, refresh)
			outcomes <- deviceOutcome{published: count, failure: code, err: err}
		})
	}
	workers.Wait()
	close(outcomes)
	var result error
	for outcome := range outcomes {
		published.Add(int64(outcome.published))
		if failure == "" {
			failure = outcome.failure
		}
		if outcome.err != nil {
			result = errors.Join(result, outcome.err)
		}
	}
	if failure == "" && result != nil {
		failure = sdkFailureCode
	}
	return true, result
}

func (a *Adapter) refreshInventory(ctx context.Context) (bool, string, error) {
	healthEpoch := a.healthFailures.Load()
	entries, err := a.client.inventory(ctx)
	if err != nil {
		a.forceInventory.Store(true)
		if ctx.Err() != nil {
			return false, "", ctx.Err()
		}
		a.providerFailure(ctx, "inventory", err)
		return false, failureCode(err), a.accountUnavailable(ctx, failureCode(err))
	}
	if err = a.reconcileMembership(ctx, entries); err != nil {
		return false, sdkFailureCode, err
	}
	a.lastInventory = time.Now()
	if healthy, healthErr := a.healthyInventory(ctx, healthEpoch); !healthy || healthErr != nil {
		return false, sdkFailureCode, healthErr
	}
	if assessment := a.needsAssessment.Load(); assessment != 0 {
		if err = a.assessOwned(ctx); err != nil {
			return false, sdkFailureCode, err
		}
		if !a.needsAssessment.CompareAndSwap(assessment, 0) {
			return false, "", nil
		}
	}
	return true, "", nil
}

func (a *Adapter) reconcileMembership(ctx context.Context, entries []inventoryEntry) error {
	byID := make(map[lockID]inventoryEntry, len(entries))
	for _, entry := range entries {
		byID[entry.ID] = entry
	}
	for _, runtime := range a.devices {
		if err := acquire(ctx, runtime.gate); err != nil {
			return err
		}
		runtime.entry = nil
		if runtime.config != nil {
			if entry, ok := byID[lockID(runtime.config.LockID)]; ok {
				runtime.entry = &entry
			}
		}
		runtime.updatePushTarget()
		<-runtime.gate
	}
	return nil
}

func (a *Adapter) pollDevice(ctx context.Context, runtime *deviceRuntime, refresh bool) (int, string, error) {
	if err := acquire(ctx, runtime.gate); err != nil {
		return 0, "", err
	}
	defer func() { runtime.updatePushTarget(); <-runtime.gate }()
	runtime.pushRecoveryUsed = false
	if runtime.entry == nil {
		return 0, "", a.unavailable(ctx, runtime, "device_missing")
	}
	if runtime.entry.UserType != roleSuperuser {
		return 0, "", a.unavailable(ctx, runtime, "unsupported_role")
	}
	published := 0
	if refresh || needsRecovery(runtime) {
		count, code, err := a.refreshDetail(ctx, runtime)
		published += count
		if err != nil {
			return published, code, err
		}
	}
	if !runtime.online {
		return published, "", nil
	}
	report, err := a.client.status(ctx, runtime.entry.ID)
	if err != nil {
		var code string
		code, err = a.targetFailure(ctx, runtime, "status", err)
		return published, code, err
	}
	if report.Online != nil && !*report.Online {
		return published, "", a.unavailable(ctx, runtime, "device_offline")
	}
	keys := []string{keyLock, keyDoorOpen}
	if report.BatteryPresent {
		keys = append(keys, keyBattery)
	}
	count, err := a.publish(ctx, runtime, report, keys)
	published += count
	if err != nil {
		return published, sdkFailureCode, err
	}
	return published, "", nil
}

func needsRecovery(runtime *deviceRuntime) bool {
	if !runtime.online || len(runtime.fields) != 3 {
		return true
	}
	for _, field := range runtime.fields {
		if !field.available {
			return true
		}
	}
	return false
}

func (a *Adapter) refreshDetail(ctx context.Context, runtime *deviceRuntime) (int, string, error) {
	detail, err := a.client.detail(ctx, *runtime.entry)
	if err != nil {
		var code string
		code, err = a.targetFailure(ctx, runtime, "detail", err)
		return 0, code, err
	}
	if detail.Device.Model != supportedModel {
		return 0, "", a.unavailable(ctx, runtime, "unsupported_model")
	}
	if err = a.register(ctx, runtime, detail.Device); err != nil {
		return 0, sdkFailureCode, err
	}
	runtime.channel = detail.Channel
	if detail.Report.Online == nil || !*detail.Report.Online {
		return 0, "", a.unavailable(ctx, runtime, "device_offline")
	}
	runtime.online = true
	count, err := a.publish(ctx, runtime, detail.Report, []string{keyLock, keyDoorOpen, keyBattery})
	if err != nil {
		return count, sdkFailureCode, err
	}
	return count, "", nil
}

func (a *Adapter) targetFailure(
	ctx context.Context,
	runtime *deviceRuntime,
	operation string,
	err error,
) (string, error) {
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	a.providerFailure(ctx, operation, err)
	code := failureCode(err)
	switch code {
	case codeAuthRejected, codeValidation, codeExpired:
		a.forceInventory.Store(true)
		a.needsAssessment.Add(1)
		invalidateRuntime(runtime)
		runtime.updatePushTarget()
		if healthErr := a.unhealthyAccount(ctx, code); healthErr != nil {
			return code, healthErr
		}
		return code, nil // Core derives unavailability from health and rejects explicit reports while unhealthy.
	}
	return code, a.unavailable(ctx, runtime, code)
}

func (a *Adapter) accountUnavailable(ctx context.Context, reason string) error {
	a.needsAssessment.Add(1)
	if err := a.unhealthyAccount(ctx, reason); err != nil {
		return err
	}
	for _, runtime := range a.devices {
		if err := acquire(ctx, runtime.gate); err != nil {
			return err
		}
		invalidateRuntime(runtime)
		runtime.updatePushTarget()
		<-runtime.gate
	}
	return nil
}

func (a *Adapter) healthyInventory(ctx context.Context, epoch uint64) (bool, error) {
	a.healthMu.Lock()
	defer a.healthMu.Unlock()
	if a.healthFailures.Load() != epoch {
		a.forceInventory.Store(true)
		return false, nil
	}
	err := a.session.SetHealth(
		ctx,
		adapter.HealthReport{Status: adapter.HealthHealthy, SourceObservedAt: time.Now().UTC()},
	)
	return err == nil, err
}

func (a *Adapter) unhealthyAccount(ctx context.Context, reason string) error {
	a.healthFailures.Add(1)
	a.healthMu.Lock()
	defer a.healthMu.Unlock()
	return a.session.SetHealth(ctx, adapter.HealthReport{Status: adapter.HealthUnhealthy,
		SourceObservedAt: time.Now().UTC(), ReasonCode: reasonPrefix + reason})
}

func (a *Adapter) assessOwned(ctx context.Context) error {
	for _, runtime := range a.devices {
		if err := acquire(ctx, runtime.gate); err != nil {
			return err
		}
		err := a.unavailable(ctx, runtime, "initializing")
		runtime.updatePushTarget()
		<-runtime.gate
		if err != nil {
			return err
		}
	}
	return nil
}

func (a *Adapter) providerFailure(ctx context.Context, operation string, err error) {
	a.logger.WarnContext(ctx, "August request failed", slog.String("event", "august.request_failed"),
		slog.String("operation", operation), slog.String("error_code", failureCode(err)))
}
