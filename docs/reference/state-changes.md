# State changes

Core records each change of a catalogued yes/no or text State field.
`POST /v1/entities/{entity_id}/state/changes` returns those changes as a
held-value timeline or, for a yes/no field, as bucketed time-true totals. It is
read-only. Numeric fields use [State history summaries](history-queries.md).

## What Core records

The `state_changes` table holds one row per change: Entity, field path,
`observed_at`, `receive_order` and the field's compact JSON value. An **applied**
Observation records each boolean or string field of its Entity type whose value
differs from the Entity's previous State, or every such field when there was no
previous State. Unchanged, duplicate and rejected reports record nothing. An
absent optional field is recorded as JSON `null`, a known value rather than
unknown evidence. Rows commit in the Observation's projection transaction.

Changes are detected in receive order, the order that sets canonical State
([ADR 0010](../adr/0010-order-state-by-core-receive-order.md)). Queries order them by
`(observed_at, receive_order)`, the time axis numeric rollups use. Core assigns
`observed_at` on receipt, so the two orders agree except across clock
adjustments, which are not corrected.

Fresh stores create `state_changes` with the current schema. The legacy Goose
36 schema already contains changes backfilled by migration 31: the first retained
accepted report of an Entity records every field because its earlier State is
unknown, and later reports record only changes, as live ingest does. Offline
conversion with `hearthd migrate --from SOURCE --to TARGET` copies those retained
rows unchanged; it does not replay Observations.

## Retention

The observation-retention prune pass removes raw Observations and Entity Events
only; it does not delete `state_changes`. Changes therefore remain queryable
after their source Observations are pruned, including before the start of the
retained Observation window. Nothing synthesizes changes that were never
recorded.

## Requests

```json
{
  "range": {"from": "2026-11-07T14:40:00Z", "to": "2026-11-08T14:40:00Z"},
  "select_field": "",
  "result": {"kind": "timeline"}
}
```

`select_field` is required: `""` selects the root and a path such as `"/mode"`
selects an accepted field for the Entity type. Only boolean and string fields are
accepted. Ranges are half-open `[from, to)` UTC instants with `from < to` and
`to` no later than query evaluation; offsets are normalized.

A summary sets `"result": {"kind": "summary", "bucket": {"duration": "1h",
"alignment": "range_start"}}`. It requires a yes/no field and a bucket that is a
whole number of minutes. A timeline takes no bucket.

## Responses

Every response carries `kind`, `entity_id`, `select_field`, `range`,
`time_axis: "observed_at"` and `coverage: {"basis": "retained_changes",
"completeness": "unverified", "seeded": bool}`. `seeded` is true when a change
before `from` set the opening value.

A `timeline` has contiguous `intervals` covering the range. Each is
`{"kind": "value", "from", "to", "value"}` or, before the first known value when
nothing is seeded, `{"kind": "unknown", "from", "to"}`. Equal neighbors are
coalesced, and a change at an interval's start instant replaces it.

A `summary` has `bucket` (normalized, for example `1h0m0s`) and `buckets`,
with one entry per bucket. Each entry carries `range` and the fields below; the
last range is clipped at `to`:

| Field | Meaning |
| --- | --- |
| `seconds_true` | Time the field held `true` inside the bucket |
| `transitions_into_true` | Changes into `true` from a known `false` or `null` inside the bucket; a change from unknown is not counted |
| `known_seconds` | Time with a known value inside the bucket |

## Limits and errors

Queries bound the changes read, buckets, and output size. Requests follow the
numeric history operation and require `Content-Type: application/json`. Current
bounds are in [change filters](../../blood/hearthd/src/core/devices/change_filters.blood)
and the [HTTP handler](../../blood/hearthd/src/api/query_entity_state_changes.blood);
[query types](../../blood/hearthd/src/core/devices/state_change_query.blood) define
request and result shapes. Problem responses use standard `title`, `status`, and
`detail` fields and a machine-readable `code`.

| Status | Code | Condition |
| --- | --- | --- |
| 400 | `invalid_query` | Malformed JSON or shape, a summary without a bucket, a timeline with one, bad duration text, malformed field pointer, or bad Entity ID |
| 404 | `entity_not_found` | Unknown Entity |
| 415 | `invalid_query` | Unsupported media type |
| 422 | `invalid_query` | Invalid range or bucket, or a field that records no changes |
| 422 | `unsupported_source` | Stateless Entity |
| 422 | `value_type` | A summary of a text field |
| 422 | `query_limit` | Too many changes or buckets, or oversized output |
| 503 | `query_canceled` | Caller-owned cancellation |
| 500 | `internal_error` | Unexpected service, persistence, or encoding failure |

A request body over 1 MiB receives HTTP 413 before dispatch; an oversized-body
rejection by the HTTP layer may carry no problem code. Error details never echo
State or request contents.
