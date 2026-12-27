# Numeric State history summaries

`POST /v1/entities/{entity_id}/state/history` summarizes one catalogued numeric
State field from retained accepted reports. It reads one-minute rollup cells,
updated atomically when Core records each applied or unchanged Observation.
The operation is read-only. The existing GET on the same path remains the
receive-ordered audit view. It returns state updates by default and accepts
`disposition=state-updates|all|applied|unchanged|rejected`; its values are
canonical. Yes/no and text fields use [State changes](state-changes.md).

```json
{
  "range": {"from": "2026-11-01T00:00:00Z", "to": "2026-11-02T00:00:00Z"},
  "select_field": "",
  "result": {
    "kind": "summary",
    "metrics": {
      "low": {"operation": "min"},
      "high": {"operation": "max"},
      "mean": {"operation": "sample_mean"}
    },
    "bucket": {"duration": "5m", "alignment": "range_start"}
  }
}
```

## Selection and range

`select_field` is required: `""` selects a numeric root, and a path such as
`"/value"` selects a numeric field in the Entity type's generated field catalog.
Boolean, string, unknown, and stateless sources are not numeric sources.
Core aggregates once in canonical units, then returns `canonical` and `display`
metric groups together. Each group contains `unit` and `metrics`; display also
contains `label` and `fraction_digits`. History groups carry no declared `range`;
read the Entity detail for bounds.
There is no `include` or `units` selector on this HTTP operation.
Clients format without reconversion; see
[quantity metadata and read units](units.md).

Ranges use UTC RFC3339 instants, with `from < to` and `to` no later than query
evaluation. Offsets are normalized to UTC. `from` must be on a whole-minute
boundary. The time axis is Core `observed_at`, not the upstream clock or the
time canonical State changed. Ordering within a cell does not affect its count.

**The final minute is included whole.** For an unaligned `to`, the query includes
every report in the one-minute cell containing `to`, including reports after
`to`. For example, a `to` of `10:00:20Z` includes reports before `10:01:00Z`.
An aligned `to` of `10:00:00Z` excludes the cell starting at `10:00:00Z`.
The response preserves the requested range and clips its last bucket's displayed
end at `to`; that end does not imply sub-minute sample precision.

## Metrics and buckets

`result.kind` must be `summary`. `metrics` is a nonempty object of caller-named
`min`, `max`, or `sample_mean` operations. Every accepted report counts,
including unchanged reports. `sample_mean` is an arithmetic sample mean, not a
time-weighted or circular mean. Empty buckets render every metric as JSON null.
No current State or prior report fills a bucket without samples.

Canonical integer extrema retain integer JSON encoding. Rollup writes and query
merges keep exact rational sums for integers and finite floating-point samples,
including sums beyond int64 and cancellation between large values. The mean
rounds to binary64 only when returned. SQLite stores the sum as text and performs
no numeric aggregation. Household projection happens after these reductions. It
uses positive-affine float64 conversion without rounding to display precision.
Gaps remain gaps.

Omit `bucket` for overall `canonical.metrics` and `display.metrics`.
With `bucket`, its `duration` is a positive duration string (for example
`5m` or `1h`) for a whole number of minutes, and `alignment` is `range_start`.
All buckets are emitted, including empty buckets. Durations are normalized in
the response (`5m` becomes `5m0s`); the response contains `bucket` and `buckets`
instead of overall metric groups. Each bucket shares one `range` and carries
its own `canonical` and `display` groups, including null metrics for gaps.

Every response includes Entity ID, range, `time_axis: "observed_at"`, and
`coverage: {"basis":"retained_observations","completeness":"unverified"}`.
Coverage describes retained evidence, not physical truth, freshness, or complete
collection.

## Null policy

`result.nulls` is `reject` (the default) or `gap`. A missing optional field and a
known JSON null both count as null samples. Null is never zero or a skipped sample.

| Reports in a bucket | `reject` | `gap` |
| --- | --- | --- |
| 40, 60 | min 40, max 60, mean 50 | Same |
| 40, null, 60 | `value_type` | Every metric is null |
| Null only | `value_type` | Every metric is null |
| No reports | Every metric is null | Same |
| A nonnumeric value | `value_type` | Still `value_type` |

For an unbucketed summary, the policy applies to the entire range. Failure
never returns partial aggregates. For an optional numeric-setting field, use
`"select_field":"/value"` and `"nulls":"gap"`.

## Retention and conversion

`hearthd` writes minute cells in the same transaction as each accepted
Observation and its Device Fact handoff. Duplicate and rejected reports never
change a cell, and no asynchronous projector or catch-up process is involved.
The observation-retention prune pass removes raw Observations and Entity Events
only; it does not delete `observation_rollups` cells. A summary can therefore
include samples whose raw Observations have been pruned, and pruning does not
reconstruct missing evidence or promise a durable snapshot.

Fresh stores create the rollup table with the current schema. Offline conversion
of a stopped Goose 36 original with `hearthd migrate --from SOURCE --to TARGET`
copies retained `observation_rollups` unchanged; it does not replay Observations
or recompute cells.

## Limits and errors

Queries enforce metric, bucket, and encoded-output bounds. Request bodies require
`Content-Type: application/json`; the HTTP layer limits request bodies to 1 MiB.
Current validation and bounds are in
[history query validation](../../blood/hearthd/src/core/devices/history_query_validation.blood)
and the [HTTP handler](../../blood/hearthd/src/api/query_entity_state_history.blood).
There are no expression evaluations, raw row reads, cursors, or expression/source
limits on this endpoint.

Problem responses use standard `title`, `status`, and `detail` fields and a
machine-readable `code`:

| Status | Code | Condition |
| --- | --- | --- |
| 400 | `invalid_query` | Malformed JSON, request shape, metric operation, duration text, field selector, or Entity ID |
| 404 | `entity_not_found` | Unknown Entity |
| 415 | `invalid_query` | Unsupported media type |
| 422 | `invalid_query` | Invalid domain range, bucket, metric name, or numeric field |
| 422 | `unsupported_source` | Stateless Entity |
| 422 | `value_type` | Null under `reject`, or a nonnumeric retained sample |
| 422 | `query_limit` | Too many buckets or oversized output |
| 503 | `query_canceled` | Caller-owned cancellation |
| 500 | `internal_error` | Unexpected service, persistence, or encoding failure |

Oversized request bodies may be rejected as `413` without a problem code.
Error details never echo State or request contents.

## MCP aggregate queries

`query_entity_state_history` exposes the same canonical aggregation, range,
metric, bucket, and null semantics to agents. Supply `entity_id` alongside the
HTTP request's `range`, `select_field`, and `result` fields. Unlike the paired HTTP
response, MCP retains a single representation: the result has `kind`, `range`,
`time_axis`, `coverage`, a single `quantity` metadata object, and either
top-level `metrics` or `bucket` with `buckets` whose entries carry `range` and
`metrics` only. Omit `units` for household units or pass `"units":"canonical"`;
an unknown value returns `invalid_arguments`. The tool returns summaries and
aggregates, not raw audit observations.

MCP bounds raw arguments to 1 MiB and the final encoded aggregate result to 4 MiB
in the [MCP query handler](../../blood/hearthd/src/tools/query_entity_state_history.blood).
Malformed query shape or options return `invalid_request`; a malformed or missing
`entity_id` returns `invalid_entity_id` or `invalid_arguments`, and a malformed
metric operation or `units` value returns `invalid_arguments`. Domain failures
keep distinct structured codes: `entity_not_found`, `invalid_query`,
`unsupported_source`, `value_type`, `query_limit`, and `query_canceled`.
`list_entity_state_history` remains the separate canonical audit tool.

## Compatibility

The POST operation no longer accepts `select_expr`, observation pages, timelines,
`duration_where`, `transitions_into`, filters, or cursors. Those request shapes
return `400 invalid_query`. Numeric requests now require `select_field` and
minute-aligned starts; `expression_type` is now `value_type`.
The GET audit endpoint and Automation expressions are unchanged.
