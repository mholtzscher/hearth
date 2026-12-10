package homekit //nolint:testpackage // Drives the Adapter's internal HAP admission and Command batching.

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

type executedWrite struct {
	id, operation string
	parameters    any
}

type recordingExecutor struct {
	writes chan executedWrite
	err    error
}

func (recorder recordingExecutor) ExecuteCommand(ctx context.Context, id, operation string, parameters any) error {
	select {
	case recorder.writes <- executedWrite{id: id, operation: operation, parameters: parameters}:
		return recorder.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestLightBatchOrdersSeparateCommandsAndFillsMissingColor(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		calls := make(chan executedWrite, 3)
		runner := newCommandRunner(t.Context(), recordingExecutor{writes: calls},
			func(string) Entity {
				return Entity{Enabled: true, Availability: "available",
					State: &EntityState{Value: json.RawMessage(`{"hue":30,"saturation":60}`)}}
			}, slog.New(slog.DiscardHandler))
		defer runner.close()
		require.Zero(t, runner.submit(2, writeIntent{
			EntityID: "color", Operation: "set", Group: "hsv", Field: "hue", Parameters: map[string]any{"hue": 200},
		}))
		require.Zero(t, runner.submit(2, writeIntent{
			EntityID: "level", Operation: "set", Group: "brightness", Parameters: map[string]any{"value": 40},
		}))
		require.Zero(t, runner.submit(2, writeIntent{
			EntityID: "power", Operation: "set", Group: "on", Parameters: map[string]any{"value": true},
		}))
		synctest.Wait()
		time.Sleep(writeBatchWindow)
		synctest.Wait()
		require.Len(t, calls, 3)
		assert.Equal(t, executedWrite{"power", "set", map[string]any{"value": true}}, <-calls)
		assert.Equal(t, executedWrite{"level", "set", map[string]any{"value": 40}}, <-calls)
		assert.Equal(t, executedWrite{"color", "set", map[string]any{"hue": 200, "saturation": 60}}, <-calls)
	})
}

func TestRGBLightBatchSendsOneRGBWriteFromHueAndSaturation(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		calls := make(chan executedWrite, 2)
		runner := newCommandRunner(t.Context(), recordingExecutor{writes: calls},
			func(string) Entity {
				return Entity{Type: "hearth.colorrgb/v1", Enabled: true, Availability: "available",
					State: &EntityState{Value: json.RawMessage(`{"active":true,"red":255,"green":255,"blue":255}`)}}
			}, slog.New(slog.DiscardHandler))
		defer runner.close()
		hue := integerWriter("color", "hue", groupHSV, "hue", 0, maxHue)
		saturation := integerWriter("color", "saturation", groupHSV, "saturation", 0, maxPercent)
		for _, write := range []func() (writeIntent, int){
			func() (writeIntent, int) { return hue(float64(240)) },
			func() (writeIntent, int) { return saturation(float64(100)) },
		} {
			intent, status := write()
			require.Zero(t, status)
			require.Zero(t, runner.submit(2, intent))
		}
		time.Sleep(writeBatchWindow)
		synctest.Wait()
		require.Len(t, calls, 1)
		assert.Equal(t, executedWrite{"color", "set", map[string]any{
			"red": int64(0), "green": int64(0), "blue": int64(255),
		}}, <-calls)
	})
}

func TestXYLightBatchSendsOneXYWriteFromHueAndSaturation(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		calls := make(chan executedWrite, 1)
		runner := newCommandRunner(t.Context(), recordingExecutor{writes: calls},
			func(string) Entity {
				return Entity{Type: "hearth.colorxy/v1", Enabled: true, Availability: "available",
					State: &EntityState{Value: json.RawMessage(`{"active":true,"x":3127,"y":3290}`)}}
			}, slog.New(slog.DiscardHandler))
		defer runner.close()
		hue := integerWriter("color", "hue", groupHSV, "hue", 0, maxHue)
		saturation := integerWriter("color", "saturation", groupHSV, "saturation", 0, maxPercent)
		for _, write := range []func() (writeIntent, int){
			func() (writeIntent, int) { return hue(float64(120)) },
			func() (writeIntent, int) { return saturation(float64(100)) },
		} {
			intent, status := write()
			require.Zero(t, status)
			require.Zero(t, runner.submit(2, intent))
		}
		time.Sleep(writeBatchWindow)
		synctest.Wait()
		require.Len(t, calls, 1)
		assert.Equal(t, executedWrite{"color", "set", map[string]any{"x": int64(3000), "y": int64(6000)}}, <-calls)
	})
}

func TestLightOffSuppressesSiblingWritesAndSignalsFailure(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		calls := make(chan executedWrite, 2)
		finished := make(chan bool, 2)
		runner := newCommandRunner(t.Context(), recordingExecutor{
			writes: calls, err: &CommandError{HTTPStatus: http.StatusGatewayTimeout},
		}, func(string) Entity {
			return Entity{Enabled: true, Availability: "available", State: &EntityState{Value: json.RawMessage("true")}}
		}, slog.New(slog.DiscardHandler))
		defer runner.close()
		report := func(failed bool) { finished <- failed }
		require.Zero(t, runner.submit(2, writeIntent{
			EntityID: "level", Operation: "set", Group: "brightness", Parameters: map[string]any{"value": 50},
			finish: report,
		}))
		require.Zero(t, runner.submit(2, writeIntent{
			EntityID: "power", Operation: "set", Group: "on", Parameters: map[string]any{"value": false},
			finish: report,
		}))
		synctest.Wait()
		time.Sleep(writeBatchWindow)
		synctest.Wait()
		require.Len(t, calls, 1)
		assert.Equal(t, executedWrite{"power", "set", map[string]any{"value": false}}, <-calls)
		require.Len(t, finished, 2)
		assert.True(t, <-finished)
		assert.True(t, <-finished)
	})
}

func TestOnlyLastColorModeWrites(t *testing.T) {
	t.Parallel()
	hue := writeIntent{Group: "hsv", Field: "hue", Parameters: map[string]any{"hue": 200}}
	temperature := writeIntent{Group: "color_temperature", Parameters: map[string]any{"value": 250}}
	got := collapseWrites([]writeIntent{hue, temperature})
	require.Len(t, got, 1)
	assert.Equal(t, "color_temperature", got[0].Group)
	got = collapseWrites([]writeIntent{temperature, hue})
	require.Len(t, got, 1)
	assert.Equal(t, "hsv", got[0].Group)
}

func TestLaterLightBatchDoesNotOvertakeEarlierBatch(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		calls := make(chan executedWrite, 4)
		releasePower := make(chan struct{})
		runner := newCommandRunner(t.Context(), blockedPowerExecutor{calls, releasePower},
			func(string) Entity {
				return Entity{Enabled: true, Availability: "available",
					State: &EntityState{Value: json.RawMessage("true")}}
			}, slog.New(slog.DiscardHandler))
		defer runner.close()
		brightness := func(aid uint64, entity string, value int) {
			t.Helper()
			require.Zero(t, runner.submit(aid, writeIntent{
				EntityID: entity, Operation: "set", Group: "brightness", Parameters: map[string]any{"value": value},
			}))
		}
		require.Zero(t, runner.submit(2, writeIntent{
			EntityID: "power", Operation: "set", Group: "on", Parameters: map[string]any{"value": true},
		}))
		brightness(2, "level", 20)
		time.Sleep(writeBatchWindow)
		synctest.Wait()
		require.Len(t, calls, 1)
		assert.Equal(t, "power", (<-calls).id)

		brightness(2, "level", 80)
		brightness(3, "other", 50)
		time.Sleep(writeBatchWindow)
		synctest.Wait()
		require.Len(t, calls, 1, "only an independent accessory may dispatch while power is pending")
		assert.Equal(t, "other", (<-calls).id)

		close(releasePower)
		synctest.Wait()
		require.Len(t, calls, 2)
		assert.Equal(t, executedWrite{"level", "set", map[string]any{"value": 20}}, <-calls)
		assert.Equal(t, executedWrite{"level", "set", map[string]any{"value": 80}}, <-calls)
	})
}

type blockedPowerExecutor struct {
	calls        chan executedWrite
	releasePower chan struct{}
}

func TestUngroupedWriteSeparatesCoalescingBatches(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		calls := make(chan executedWrite, 3)
		runner := newCommandRunner(t.Context(), recordingExecutor{writes: calls}, func(string) Entity {
			return Entity{Enabled: true, Availability: "available", State: &EntityState{Value: json.RawMessage("true")}}
		}, slog.New(slog.DiscardHandler))
		defer runner.close()
		first := map[string]any{"low": 20000, "high": 25000}
		mode := map[string]any{"mode": "heat_cool"}
		later := map[string]any{"low": 21000, "high": 25000}
		for _, intent := range []writeIntent{
			{EntityID: "thermostat", Operation: "set_range", Group: groupTemperatureRange, Parameters: first},
			{EntityID: "thermostat", Operation: "set_mode", Parameters: mode},
			{EntityID: "thermostat", Operation: "set_range", Group: groupTemperatureRange, Parameters: later},
		} {
			require.Zero(t, runner.submit(2, intent))
		}
		time.Sleep(writeBatchWindow)
		synctest.Wait()
		require.Len(t, calls, 3)
		assert.Equal(t, executedWrite{"thermostat", "set_range", first}, <-calls)
		assert.Equal(t, executedWrite{"thermostat", "set_mode", mode}, <-calls)
		assert.Equal(t, executedWrite{"thermostat", "set_range", later}, <-calls)
	})
}

// This test protects the HAP write span boundary: one coalesced batch is one
// span, with the batch size, and the Core Command request joins its trace.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestExecuteBatchStartsHAPWriteSpanForCoreCall(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(previous) })

	contexts := make(chan trace.SpanContext, 2)
	runner := newCommandRunner(t.Context(), spanCapturingExecutor{contexts: contexts}, func(string) Entity {
		return Entity{Enabled: true, Availability: "available", State: &EntityState{Value: json.RawMessage("true")}}
	}, slog.New(slog.DiscardHandler))
	defer runner.close()
	failed := runner.executeBatch([]writeIntent{
		{EntityID: "power", Operation: "set", Group: "on", Parameters: map[string]any{"value": true}},
		{EntityID: "level", Operation: "set", Group: "brightness", Parameters: map[string]any{"value": 40}},
	})
	require.False(t, failed)

	spans := recorder.Ended()
	require.Len(t, spans, 1)
	write := spans[0]
	assert.Equal(t, "adapter.homekit.hap.write", write.Name())
	assert.Equal(t, int64(2), spanAttribute(write, "hearth.homekit.batch_size").AsInt64())
	assert.Equal(t, "succeeded", spanAttribute(write, "hearth.outcome").AsString())
	require.Len(t, contexts, 2)
	for range 2 {
		call := <-contexts
		assert.Equal(t, write.SpanContext().TraceID(), call.TraceID())
		assert.Equal(t, write.SpanContext().SpanID(), call.SpanID())
	}
}

// spanAttribute returns the recorded value for key, or an invalid value.
func spanAttribute(span sdktrace.ReadOnlySpan, key attribute.Key) attribute.Value {
	for _, current := range span.Attributes() {
		if current.Key == key {
			return current.Value
		}
	}
	return attribute.Value{}
}

type spanCapturingExecutor struct {
	contexts chan trace.SpanContext
	err      error
}

func (executor spanCapturingExecutor) ExecuteCommand(ctx context.Context, _, _ string, _ any) error {
	executor.contexts <- trace.SpanContextFromContext(ctx)
	return executor.err
}

func (e blockedPowerExecutor) ExecuteCommand(ctx context.Context, id, operation string, parameters any) error {
	e.calls <- executedWrite{id, operation, parameters}
	if id != "power" {
		return nil
	}
	select {
	case <-e.releasePower:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
