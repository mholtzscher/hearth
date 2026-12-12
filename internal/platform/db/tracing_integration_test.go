//go:build integration

package db //nolint:testpackage // Tests exercise package-private tracing helpers with real SQLite.

import (
	"context"
	"database/sql"
	"database/sql/driver"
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

// This test protects failed-statement spans: SQLite failures get a fixed
// error.type naming their class, and a skipped driver path records nothing.
func TestSpanErrorAttributesNameSQLiteFailures(t *testing.T) {
	t.Parallel()
	conn, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if _, err = conn.ExecContext(
		t.Context(),
		"CREATE TABLE t (x INTEGER UNIQUE); INSERT INTO t VALUES (1)",
	); err != nil {
		t.Fatal(err)
	}
	_, constraintErr := conn.ExecContext(t.Context(), "INSERT INTO t VALUES (1)")
	_, syntaxErr := conn.ExecContext(t.Context(), "NOT SQL")
	for _, tc := range []struct {
		err  error
		want string
	}{
		{constraintErr, "sqlite_constraint"},
		{syntaxErr, "sqlite_error"},
		{context.Canceled, "canceled"},
	} {
		attrs := spanErrorAttributes(tc.err)
		if len(attrs) != 1 || attrs[0].Key != "error.type" || attrs[0].Value.AsString() != tc.want {
			t.Errorf("spanErrorAttributes(%T) = %v, want only error.type=%q", tc.err, attrs, tc.want)
		}
	}
	if attrs := spanErrorAttributes(driver.ErrSkip); len(attrs) != 0 {
		t.Errorf("spanErrorAttributes(driver.ErrSkip) = %v, want no attributes", attrs)
	}
}
