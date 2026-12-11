//go:build integration

package db //nolint:testpackage // Tests exercise production Open against a real SQLite file.

import (
	"context"
	"path/filepath"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric/noop"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

// TestOpenKeepsPoolMetricsWithoutStatementDuration protects the SQLite metric
// split: statement timing lives on otelsql spans, so the per-statement
// db.client.operation.duration histogram must not be registered, while the
// single-connection pool state stays observable.
//
//nolint:paralleltest // Replaces the process-wide MeterProvider.
func TestOpenKeepsPoolMetricsWithoutStatementDuration(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	t.Cleanup(func() { otel.SetMeterProvider(noop.NewMeterProvider()) })

	database, err := Open(t.Context(), filepath.Join(t.TempDir(), "metrics.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if _, execErr := database.ExecContext(t.Context(), "SELECT 1"); execErr != nil {
		t.Fatal(execErr)
	}

	var data metricdata.ResourceMetrics
	if collectErr := reader.Collect(context.Background(), &data); collectErr != nil {
		t.Fatal(collectErr)
	}
	names := map[string]bool{}
	for _, scope := range data.ScopeMetrics {
		for _, metric := range scope.Metrics {
			names[metric.Name] = true
		}
	}
	if names["db.client.operation.duration"] {
		t.Fatal("per-statement db.client.operation.duration instrument is still registered")
	}
	if !names["db.sql.connection.open"] {
		t.Fatalf("database pool metrics missing: %v", names)
	}
}
