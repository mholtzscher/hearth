//nolint:testpackage // Exercises private executor paths that own outcome telemetry.
package automations

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	tracenoop "go.opentelemetry.io/otel/trace/noop"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	"github.com/mholtzscher/hearth/internal/modules/devices"
	"github.com/mholtzscher/hearth/internal/modules/notifications"
)

// installRunTelemetry replaces the process-wide providers with recorders and
// rebuilds the lazily built Run counter against them, so each test observes
// exactly its own spans and metric points.
func installRunTelemetry(t *testing.T) (*tracetest.SpanRecorder, *sdkmetric.ManualReader) {
	t.Helper()
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	reader := sdkmetric.NewManualReader()
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	resetRunCounter()
	// Restoring the original global delegate cannot detach a provider once set,
	// so install no-op providers: other tests here expect non-recording spans and
	// no metric points.
	t.Cleanup(func() {
		otel.SetTracerProvider(tracenoop.NewTracerProvider())
		otel.SetMeterProvider(metricnoop.NewMeterProvider())
		resetRunCounter()
	})
	return recorder, reader
}

// resetRunCounter rebuilds the counter so the next increment binds the current
// global MeterProvider.
func resetRunCounter() { runCounter = sync.OnceValue(newRunCounter) }

// assertRunOutcomeSpans asserts the Run span and the Step span that ended it
// carry the same outcome and failure code, with Error status only for executor
// faults, and that the Run counter counted this outcome exactly once.
func assertRunOutcomeSpans(
	t *testing.T,
	recorder *tracetest.SpanRecorder,
	reader *sdkmetric.ManualReader,
	outcome RunOutcome,
) {
	t.Helper()
	status := string(RunOutcomeStatus(outcome))
	code := RunOutcomeFailureCode(outcome)
	spans := recorder.Ended()
	if len(spans) != 2 {
		t.Fatalf("recorded %d spans, want the Run and the Step that ended it", len(spans))
	}
	for _, span := range spans {
		attributes := spanAttributes(span)
		if attributes["hearth.outcome"] != status {
			t.Fatalf("%s hearth.outcome = %q, want %q", span.Name(), attributes["hearth.outcome"], status)
		}
		if code == nil {
			if _, found := attributes["error.type"]; found {
				t.Fatalf("%s has error.type for a successful outcome", span.Name())
			}
		} else if attributes["error.type"] != *code {
			t.Fatalf("%s error.type = %q, want %q", span.Name(), attributes["error.type"], *code)
		}
		wantStatus := codes.Unset
		if code != nil && *code == FailureExecutorFault {
			wantStatus = codes.Error
		}
		if span.Status().Code != wantStatus {
			t.Fatalf("%s status = %v, want %v", span.Name(), span.Status().Code, wantStatus)
		}
	}
	assertRunCounter(t, reader, outcome, 1)
}

// assertRunCounter sums the Run counter points that carry this outcome and code.
func assertRunCounter(
	t *testing.T,
	reader *sdkmetric.ManualReader,
	outcome RunOutcome,
	want int64,
) {
	t.Helper()
	var data metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &data); err != nil {
		t.Fatal(err)
	}
	status := string(RunOutcomeStatus(outcome))
	code := RunOutcomeFailureCode(outcome)
	var got int64
	for _, scope := range data.ScopeMetrics {
		for _, instrument := range scope.Metrics {
			if instrument.Name == "hearth.automation.runs" {
				got += countRunPoints(t, instrument, status, code)
			}
		}
	}
	if got != want {
		t.Fatalf("hearth.automation.runs{hearth.outcome=%s}=%d, want %d", status, got, want)
	}
}

// countRunPoints sums the counter points that carry this outcome and code.
func countRunPoints(
	t *testing.T,
	instrument metricdata.Metrics,
	status string,
	code *string,
) int64 {
	t.Helper()
	sum, ok := instrument.Data.(metricdata.Sum[int64])
	if !ok {
		t.Fatalf("hearth.automation.runs data = %T, want Sum[int64]", instrument.Data)
	}
	var total int64
	for _, point := range sum.DataPoints {
		if runPointMatches(point, status, code) {
			total += point.Value
		}
	}
	return total
}

// runPointMatches reports whether one counter point carries this outcome and
// failure code, requiring error.type exactly on failures.
func runPointMatches(point metricdata.DataPoint[int64], status string, code *string) bool {
	outcomeAttr, _ := point.Attributes.Value(attribute.Key("hearth.outcome"))
	if outcomeAttr.AsString() != status {
		return false
	}
	codeAttr, hasCode := point.Attributes.Value(attribute.Key("error.type"))
	if (code == nil) == hasCode {
		return false
	}
	return code == nil || codeAttr.AsString() == *code
}

// A Function failure stops the Run inside persistence; the ending Step and Run
// spans must still report the failure and the counter must count it once.
//
//nolint:paralleltest // Replaces process-wide providers and the Run counter.
func TestFailedFunctionStepRecordsRunOutcome(t *testing.T) {
	recorder, reader := installRunTelemetry(t)
	descriptor := adapters.Descriptor{
		Key:          "inspect",
		Description:  "Inspect a fixed object",
		TimeoutMS:    1000,
		InputSchema:  json.RawMessage(`{"type":"object"}`),
		OutputSchema: json.RawMessage(`{"type":"object"}`),
	}
	fingerprint, err := adapters.FingerprintDescriptor(descriptor)
	if err != nil {
		t.Fatal(err)
	}
	functions := &flowFunctionService{descriptor: descriptor, result: json.RawMessage(`{}`)}
	functions.change = func(invocation *adapters.Invocation) {
		invocation.Completion.Evidence = adapters.Failed{ReasonCode: "provider_refused"}
	}
	definition := flowDefinition(t, nil, []Step{{ID: "call", Body: FunctionStep{
		AdapterID:           "test-functions",
		FunctionKey:         "inspect",
		ContractFingerprint: fingerprint,
		Arguments:           flowLiteral(`{}`),
	}}})
	service := NewService(
		&flowEffectRepository{},
		&flowDevices{},
		Dependencies{Functions: functions},
	)
	service.executeRun(t.Context(), flowRun(definition))
	assertRunOutcomeSpans(t, recorder, reader, FailedRun{FailureCode: "provider_refused"})
}

// rejectedNotifications reports a provider rejection for every attempt.
type rejectedNotifications struct {
	AutomationNotifications

	inputs []notifications.SendInput
}

func (service *rejectedNotifications) Send(
	_ context.Context,
	input notifications.SendInput,
) (notifications.Attempt, error) {
	service.inputs = append(service.inputs, input)
	return notifications.Attempt{}, nil
}

func (service *rejectedNotifications) GetAttempt(
	_ context.Context,
	id notifications.AttemptID,
) (notifications.Attempt, error) {
	input := service.inputs[len(service.inputs)-1]
	completedAt := time.Date(2026, 10, 25, 12, 0, 0, 0, time.UTC)
	return notifications.Attempt{
		ID:            id,
		DestinationID: input.DestinationID,
		Message:       input.Message,
		CompletedAt:   &completedAt,
		Outcome:       notifications.Rejected,
		ReasonCode:    "provider_rejected",
	}, nil
}

// A rejected Notification stops the Run inside persistence; the ending Step
// and Run spans must still report the failure.
//
//nolint:paralleltest // Replaces process-wide providers and the Run counter.
func TestFailedNotificationStepRecordsRunOutcome(t *testing.T) {
	recorder, reader := installRunTelemetry(t)
	definition := flowDefinition(t, nil, []Step{{ID: "notify", Body: NotificationStep{
		DestinationID: "ndst_01980000-0000-7000-8000-000000000001",
		Title:         flowLiteral(`"Freezer"`),
		Message:       flowLiteral(`"Too warm."`),
	}}})
	service := NewService(
		&flowEffectRepository{},
		&flowDevices{},
		Dependencies{Notifications: &rejectedNotifications{}},
	)
	service.executeRun(t.Context(), flowRun(definition))
	assertRunOutcomeSpans(t, recorder, reader, FailedRun{FailureCode: "provider_rejected"})
}

// A refused parameter value fails the Run at Step reach, before any Command
// reservation; the Step span must not look successful.
//
//nolint:paralleltest // Replaces process-wide providers and the Run counter.
func TestValueResolutionFailureRecordsRunOutcome(t *testing.T) {
	recorder, reader := installRunTelemetry(t)
	definition := flowDefinition(t, nil, []Step{{ID: "set", Body: CommandStep{
		EntityID:      "ent_01980000-0000-7000-8000-000000000001",
		OperationName: "set",
		Parameters:    flowExpression(`vars.private_value.nested`),
	}}})
	service := NewService(&flowRepository{}, &flowDevices{}, Dependencies{})
	service.executeRun(t.Context(), flowRun(definition))
	assertRunOutcomeSpans(t, recorder, reader, FailedRun{FailureCode: "expression_evaluation"})
}

// A branch evaluation error ends the Run with its committed decision code.
//
//nolint:paralleltest // Replaces process-wide providers and the Run counter.
func TestBranchErrorRecordsRunOutcome(t *testing.T) {
	recorder, reader := installRunTelemetry(t)
	definition := flowDefinition(t, nil, []Step{{ID: "route", Body: IfStep{
		Conditions: Condition{
			ID:   "missing",
			Body: ExpressionCondition{Value: flowExpression(`vars.missing`)},
		},
		Then: []Step{{ID: "then", Body: SetVariablesStep{
			Assignments: map[VariableName]ValueBinding{"x": flowLiteral(`1`)},
		}}},
		Else: []Step{{ID: "else", Body: SetVariablesStep{
			Assignments: map[VariableName]ValueBinding{"y": flowLiteral(`2`)},
		}}},
	}}})
	service := NewService(&flowRepository{}, &flowDevices{}, Dependencies{})
	service.executeRun(t.Context(), flowRun(definition))
	assertRunOutcomeSpans(t, recorder, reader, FailedRun{FailureCode: "expression_type"})
}

// A fault the executor cannot advance past ends the Run as interrupted and
// fails both spans, because an operator must act on it.
//
//nolint:paralleltest // Replaces process-wide providers and the Run counter.
func TestExecutorFaultRecordsRunOutcome(t *testing.T) {
	recorder, reader := installRunTelemetry(t)
	repository := &flowEffectRepository{completionErr: errors.New("sensitive database detail")}
	definition := flowDefinition(t, nil, []Step{{ID: "set", Body: CommandStep{
		EntityID:      "ent_01980000-0000-7000-8000-000000000001",
		OperationName: "set",
		Parameters:    flowLiteral(`{}`),
	}}})
	service := NewService(repository, &flowCommandDevices{}, Dependencies{})
	service.executeRun(t.Context(), flowRun(definition))
	assertRunOutcomeSpans(t, recorder, reader, InterruptedRun{FailureCode: FailureExecutorFault})
	if repository.interrupts != 1 {
		t.Fatalf("Run interruptions = %d, want 1", repository.interrupts)
	}
}

// unavailableInterruptRepository injects a failed cleanup attempt.
type unavailableInterruptRepository struct {
	*flowEffectRepository
}

func (*unavailableInterruptRepository) InterruptRun(context.Context, RunID, time.Time) (bool, error) {
	return false, errors.New("cleanup unavailable")
}

// A fault whose interruption never committed has no terminal evidence, so
// neither span nor the counter may claim one.
//
//nolint:paralleltest // Replaces process-wide providers and the Run counter.
func TestExecutorFaultWithFailedInterruptionRecordsNoOutcome(t *testing.T) {
	recorder, reader := installRunTelemetry(t)
	repository := &unavailableInterruptRepository{flowEffectRepository: &flowEffectRepository{
		completionErr: errors.New("sensitive database detail"),
	}}
	definition := flowDefinition(t, nil, []Step{{ID: "set", Body: CommandStep{
		EntityID:      "ent_01980000-0000-7000-8000-000000000001",
		OperationName: "set",
		Parameters:    flowLiteral(`{}`),
	}}})
	service := NewService(repository, &flowCommandDevices{}, Dependencies{})
	service.executeRun(t.Context(), flowRun(definition))
	assertNoRunOutcome(t, recorder, reader)
}

// ambiguousCommitRepository reports an error from a completion that committed
// nothing, standing in for a write that committed and then failed.
type ambiguousCommitRepository struct {
	*flowEffectRepository
}

func (*ambiguousCommitRepository) CompleteRun(context.Context, RunCompletion) error {
	return errors.New("ambiguous completion")
}

func (*ambiguousCommitRepository) InterruptRun(context.Context, RunID, time.Time) (bool, error) {
	return false, nil
}

// A completion that reported an error after committing is ambiguous. Cleanup
// cannot interrupt a terminal Run, so no outcome may be claimed.
//
//nolint:paralleltest // Replaces process-wide providers and the Run counter.
func TestAmbiguousRunCommitRecordsNoOutcome(t *testing.T) {
	recorder, reader := installRunTelemetry(t)
	repository := &ambiguousCommitRepository{flowEffectRepository: &flowEffectRepository{}}
	definition := flowDefinition(t, nil, []Step{{ID: "set", Body: CommandStep{
		EntityID:      "ent_01980000-0000-7000-8000-000000000001",
		OperationName: "set",
		Parameters:    flowLiteral(`{}`),
	}}})
	service := NewService(repository, &flowCommandDevices{}, Dependencies{})
	service.executeRun(t.Context(), flowRun(definition))
	assertNoRunOutcome(t, recorder, reader)
}

// rejectingSubAutomationRepository commits a rejection instead of a child.
type rejectingSubAutomationRepository struct {
	*flowRepository

	rejection SubAutomationExecutionDetails
}

func (*rejectingSubAutomationRepository) GetAutomation(context.Context, AutomationID) (Record, error) {
	return Record{}, ErrAutomationNotFound
}

func (repo *rejectingSubAutomationRepository) AdmitSubAutomationRun(
	context.Context, SubAutomationStepInput, devices.EntityStateSnapshot, time.Time,
) (*Run, *SubAutomationExecutionDetails, error) {
	rejection := repo.rejection
	return nil, &rejection, nil
}

// A rejected Sub-Automation admission commits the parent Run failure; its reason
// code must reach the Run and Step spans and the counter.
//
//nolint:paralleltest // Replaces process-wide providers and the Run counter.
func TestRejectedSubAutomationRecordsRunOutcome(t *testing.T) {
	recorder, reader := installRunTelemetry(t)
	at := time.Date(2026, 10, 25, 12, 0, 0, 0, time.UTC)
	repository := &rejectingSubAutomationRepository{
		flowRepository: &flowRepository{},
		rejection: SubAutomationExecutionDetails{
			StartedAt: at,
			State:     SubAutomationRejected{CompletedAt: at, ReasonCode: "automation_busy"},
		},
	}
	definition := flowDefinition(t, nil, []Step{{ID: "call", Body: SubAutomationStep{
		AutomationID: "aut_01980000-0000-7000-8000-000000000001",
	}}})
	service := NewService(repository, &flowDevices{}, Dependencies{})
	service.executeRun(t.Context(), flowRun(definition))
	assertRunOutcomeSpans(t, recorder, reader, FailedRun{FailureCode: "automation_busy"})
}

// assertNoRunOutcome asserts neither span claims an outcome and no Run was counted.
func assertNoRunOutcome(
	t *testing.T,
	recorder *tracetest.SpanRecorder,
	reader *sdkmetric.ManualReader,
) {
	t.Helper()
	spans := recorder.Ended()
	if len(spans) != 2 {
		t.Fatalf("recorded %d spans, want the Run and the Step that ended it", len(spans))
	}
	for _, span := range spans {
		if _, found := spanAttributes(span)[attribute.Key("hearth.outcome")]; found {
			t.Fatalf("%s claims an outcome for uncommitted terminal evidence", span.Name())
		}
	}
	assertRunCounter(t, reader, InterruptedRun{FailureCode: FailureExecutorFault}, 0)
	assertRunCounter(t, reader, SucceededRun{}, 0)
}

// spanAttributes flattens one ended span's string attributes for assertions.
func spanAttributes(span sdktrace.ReadOnlySpan) map[attribute.Key]string {
	attributes := map[attribute.Key]string{}
	for _, attr := range span.Attributes() {
		attributes[attr.Key] = attr.Value.String()
	}
	return attributes
}
