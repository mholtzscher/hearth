package db

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"strings"

	"github.com/XSAM/otelsql"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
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
// values. Row iteration, connection reset, prepare, and connect spans are
// omitted as noise, and a statement outside an existing trace gets no span.
func openTraced(dsn string) (*sql.DB, error) {
	return otelsql.Open("sqlite", dsn,
		otelsql.WithAttributes(attribute.String("db.system.name", "sqlite")),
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
