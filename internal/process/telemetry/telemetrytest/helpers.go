// Package telemetrytest shares the completion-event assertions the Core modules
// use: a synchronous log sink and a manual metric reader. It carries no
// production behavior.
package telemetrytest

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric/noop"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

// Sink is a synchronous JSON log destination for one completion event. Hooks run
// inline, so one goroutine owns the buffer.
type Sink struct {
	buffer strings.Builder
}

// Logger returns a logger writing every attribute to the sink as JSON.
func (sink *Sink) Logger() *slog.Logger {
	return slog.New(sink)
}

// Enabled reports every level as enabled.
func (*Sink) Enabled(context.Context, slog.Level) bool { return true }

// Handle appends one JSON-encoded record.
func (sink *Sink) Handle(_ context.Context, record slog.Record) error {
	fields := map[string]any{"level": record.Level.String(), "message": record.Message}
	record.Attrs(func(attr slog.Attr) bool {
		fields[attr.Key] = attr.Value.Any()
		return true
	})
	encoded, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	sink.buffer.Write(encoded)
	sink.buffer.WriteByte('\n')
	return nil
}

// WithAttrs keeps the same sink, matching a handler that ignores groups.
func (sink *Sink) WithAttrs([]slog.Attr) slog.Handler { return sink }

// WithGroup keeps the same sink, matching a handler that ignores groups.
func (sink *Sink) WithGroup(string) slog.Handler { return sink }

// Records decodes every record written so far.
func (sink *Sink) Records(t testing.TB) []map[string]any {
	t.Helper()
	records := make([]map[string]any, 0)
	decoder := json.NewDecoder(strings.NewReader(sink.buffer.String()))
	for {
		var record map[string]any
		err := decoder.Decode(&record)
		if err == io.EOF {
			return records
		}
		if err != nil {
			t.Fatalf("decode completion log: %v", err)
		}
		records = append(records, record)
	}
}

// InstallMeter installs a manual reader on the global MeterProvider and returns
// it. Cleanup installs a no-op provider; it never restores the previous global
// delegate, which would keep recording.
func InstallMeter(t testing.TB) *sdkmetric.ManualReader {
	t.Helper()
	reader := sdkmetric.NewManualReader()
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	t.Cleanup(func() { otel.SetMeterProvider(noop.NewMeterProvider()) })
	return reader
}

// CounterPoints collects the data points one int64 counter recorded.
func CounterPoints(t testing.TB, reader *sdkmetric.ManualReader, name string) []metricdata.DataPoint[int64] {
	t.Helper()
	var data metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &data); err != nil {
		t.Fatal(err)
	}
	for _, scope := range data.ScopeMetrics {
		for _, instrument := range scope.Metrics {
			if instrument.Name != name {
				continue
			}
			sum, ok := instrument.Data.(metricdata.Sum[int64])
			if !ok {
				t.Fatalf("metric %s data = %T, want Sum[int64]", name, instrument.Data)
			}
			return sum.DataPoints
		}
	}
	return nil
}

// FindCounterPoint returns the data point matching status and, when codeKey is
// set, that code attribute's value. A code that is absent matches "".
func FindCounterPoint(
	points []metricdata.DataPoint[int64],
	status, codeKey, code string,
) (metricdata.DataPoint[int64], bool) {
	for _, point := range points {
		if AttributeString(point.Attributes, "hearth.status") != status {
			continue
		}
		if codeKey != "" && AttributeString(point.Attributes, "hearth."+codeKey) != code {
			continue
		}
		return point, true
	}
	return metricdata.DataPoint[int64]{}, false
}

// AttributeString returns one string attribute, or "" when absent.
func AttributeString(attributes attribute.Set, key string) string {
	value, ok := attributes.Value(attribute.Key(key))
	if !ok {
		return ""
	}
	return value.AsString()
}

// HasAttribute reports whether an attribute is present.
func HasAttribute(attributes attribute.Set, key string) bool {
	_, ok := attributes.Value(attribute.Key(key))
	return ok
}
