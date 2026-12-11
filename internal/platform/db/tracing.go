package db

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"strings"

	"github.com/XSAM/otelsql"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/trace"
	"modernc.org/sqlite"
)

// sqlcNamePrefix starts every sqlc-generated statement, for example
// "-- name: CreateCommand :exec".
const sqlcNamePrefix = "-- name: "

// openTraced opens database/sql through otelsql, which creates spans from the
// global TracerProvider and so costs only no-op calls while tracing is off.
//
// A statement's span is named "sqlite <QueryName>" from its sqlc name comment,
// or "sqlite <method>" for handwritten and migration SQL. Spans never carry
// statement text, arguments, or error text, because those can contain stored
// values; a failed statement records only a fixed error.type, such as
// "sqlite_busy". Row iteration, connection reset, prepare, and connect spans are
// omitted as noise, and a statement outside an existing trace gets no span.
//
// A no-op meter provider leaves the per-statement
// db.client.operation.duration instrument unregistered. Statement timing is
// already on each span, and the histogram duplicated it at every query; pool
// state keeps using the global MeterProvider through RegisterDBStatsMetrics.
func openTraced(dsn string) (*sql.DB, error) {
	return otelsql.Open("sqlite", dsn,
		otelsql.WithAttributes(attribute.String("db.system.name", "sqlite")),
		otelsql.WithMeterProvider(noop.NewMeterProvider()),
		otelsql.WithSpanNameFormatter(func(_ context.Context, method otelsql.Method, query string) string {
			if name := sqlcQueryName(query); name != "" {
				return "sqlite " + name
			}
			return "sqlite " + string(method)
		}),
		otelsql.WithAttributesGetter(func(
			_ context.Context, _ otelsql.Method, query string, _ []driver.NamedValue,
		) []attribute.KeyValue {
			if name := sqlcQueryName(query); name != "" {
				return []attribute.KeyValue{attribute.String("db.query.summary", name)}
			}
			return nil
		}),
		otelsql.WithSpanErrorAttributesGetter(spanErrorAttributes),
		otelsql.WithSpanOptions(otelsql.SpanOptions{
			DisableQuery:         true,
			DisableErrSkip:       true,
			RecordError:          func(error) bool { return false },
			OmitConnResetSession: true,
			OmitConnPrepare:      true,
			OmitRows:             true,
			OmitConnectorConnect: true,
			// Background pollers such as the outbox relays run statements
			// outside any trace; a root span per tick would flood the backend.
			// Transaction begins take microseconds and carry no information.
			SpanFilter: func(ctx context.Context, method otelsql.Method, _ string, _ []driver.NamedValue) bool {
				return method != otelsql.MethodConnBeginTx && trace.SpanContextFromContext(ctx).IsValid()
			},
		}),
	)
}

// sqlcQueryName returns the query name from a sqlc name comment, or "" when the
// statement has none.
func sqlcQueryName(query string) string {
	rest, found := strings.CutPrefix(strings.TrimSpace(query), sqlcNamePrefix)
	if !found {
		return ""
	}
	name, _, _ := strings.Cut(rest, " ")
	return name
}

// SQLite primary result codes Hearth names on failed statement spans.
const (
	sqliteBusy       = 5
	sqliteConstraint = 19
)

// spanErrorAttributes names a failed statement with a fixed error.type. The
// error text is never recorded, because SQLite messages can quote values.
func spanErrorAttributes(err error) []attribute.KeyValue {
	code := "sqlite_error"
	var sqliteErr *sqlite.Error
	switch {
	case errors.Is(err, driver.ErrSkip):
		return nil
	case errors.Is(err, context.Canceled):
		code = "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		code = "timeout"
	case errors.As(err, &sqliteErr):
		// Extended result codes keep the primary code in the low byte.
		switch sqliteErr.Code() & 0xff {
		case sqliteBusy:
			code = "sqlite_busy"
		case sqliteConstraint:
			code = "sqlite_constraint"
		}
	}
	return []attribute.KeyValue{attribute.String("error.type", code)}
}
