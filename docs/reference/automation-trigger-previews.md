# Trigger previews and threshold proposals

A Trigger preview estimates when one unsaved hold Trigger would have completed
over retained history. A threshold proposal previews a fixed ladder of candidate
values and chooses one by match count. Both are read-only: they save no
definition, start no Run, and send no notification.

Use them before presenting a detection, so the person sees which threshold they
are choosing and how often it would have fired. Preview is an estimate from
retained evidence, not a replay of admission. It uses minute cells and State
change intervals, and it ignores Fact age, restarts, enablement, Conditions and
the busy rule. In particular, a preview over a range that contains a Baseline
hold can report a match that live admission would not have admitted because a
different Run was active or a Condition was false.

Preview supports `held_state`, `held_availability` and `held_baseline` Triggers.
Observation, Entity Event and Cron Triggers are rejected.

## Prerequisites and discovering IDs

Preview references an Entity by canonical ID. The Entity must exist; preview
does not require it to be enabled or currently available. Default ranges use the
configured Observation retention window, so history reads stay inside that
window.

```sh
curl http://127.0.0.1:8080/v1/entities
curl http://127.0.0.1:8080/v1/entities/ent_...
```

## Preview contract

### HTTP

`POST /v1/automations/trigger-previews`

```json
{
  "trigger": {
    "id": "deck-door-open",
    "kind": "held_state",
    "entity_id": "ent_01950000-0000-7000-8000-000000000001",
    "comparisons": [{"value_pointer": "", "operator": "eq", "operand": true}],
    "for_seconds": 28800
  },
  "range": {"from": "2026-11-01T00:00:00Z", "to": "2026-11-08T00:00:00Z"}
}
```

The `trigger` member is one canonical definition Trigger object. `range` is
optional; when omitted it defaults to the Observation retention window ending
now, capped at 30 days so numeric previews stay inside the one-minute evidence
bound. `from` and `to` must be UTC RFC 3339 timestamps, `from` must be before
`to`, `to` must not be in the future, and `from` must not precede the retention
window.

```json
{
  "range": {"from": "2026-11-01T00:00:00Z", "to": "2026-11-08T00:00:00Z"},
  "evidence_from": "2026-11-01T00:00:00Z",
  "match_count": 2,
  "truncated": false,
  "matches": [
    {"started_at": "2026-11-05T09:12:00Z", "due_at": "2026-11-05T17:12:00Z",
     "ended_at": "2026-11-05T21:48:00Z", "evidence": true},
    {"started_at": "2026-11-02T07:04:00Z", "due_at": "2026-11-02T15:04:00Z",
     "evidence": true}
  ]
}
```

`matches` is newest first and holds at most 100 entries. `match_count` counts
every completed match in the range, and `truncated` is true when it exceeds the
returned list. `ended_at` is absent when the predicate still held at `to`.
`evidence_from` is the earliest retained evidence used in the range, and is
absent when the range holds no retained evidence.

### MCP

`preview_automation_trigger` takes the same `trigger` object and optional `range`,
and returns the same preview in snake_case. The tool is read-only and available
to the Agent alongside the Automation tools.

## Match semantics

- A match is one continuous stretch in which the Trigger predicate holds for at
  least `for_seconds`. It is reported once, with `due_at = started_at +
  for_seconds`, mirroring the point at which a hold completes.
- A yes/no or text `held_state` field is evaluated on State change intervals. An
  interval marked unknown, or an interval before the first known value, never
  matches.
- A numeric `held_state` field is evaluated per retained one-minute cell. `gt`
  and `gte` use the minute's minimum; `lt` and `lte` use its maximum. A minute
  without a sample continues the previous minute's result.
- Every comparison in a `held_state` Trigger must hold. `eq` and `ne` are rejected
  on numeric fields as `unsupported_comparison`.
- `held_availability` is evaluated on effective availability intervals. An
  interval before the first retained transition, or with `Known == false`, never
  matches.
- `held_baseline` compares each minute with the Baseline of that minute's
  household-local hour. The Baseline uses only earlier retained days. A missing
  Baseline or a reading inside the threshold is a non-match; a minute without a
  sample continues the previous minute's result.
- Evidence is the selected value for a State field, `{"status","reason_code"}`
  for availability, and `{"value","threshold","baseline":{...}}` for a Baseline
  match. Numeric values and Baselines are canonical units.

Preview and live admission use the same Baseline sample, median, spread and
absence rules, so a proposed Baseline value means the same thing in both.

## Threshold proposals

### HTTP

`POST /v1/automations/trigger-proposals`

```json
{
  "trigger": {
    "id": "deck-door-open",
    "kind": "held_state",
    "entity_id": "ent_01950000-0000-7000-8000-000000000001",
    "comparisons": [{"value_pointer": "", "operator": "eq", "operand": true}],
    "for_seconds": 60
  },
  "solve": "for_seconds",
  "max_matches": 2,
  "range": {"from": "2026-10-01T00:00:00Z", "to": "2026-10-31T00:00:00Z"}
}
```

`solve` names the value to replace: `for_seconds`, `operand` or `deviations`.
`max_matches` is 0 to 20; omitted or 0 means 2. The response carries the solved
Trigger, its full preview, the candidate ladder, and `quantity` for a numeric
field.

```json
{
  "trigger": {
    "id": "deck-door-open",
    "kind": "held_state",
    "entity_id": "ent_01950000-0000-7000-8000-000000000001",
    "comparisons": [{"value_pointer": "", "operator": "eq", "operand": true}],
    "for_seconds": 28800
  },
  "preview": {
    "range": {"from": "2026-10-01T00:00:00Z", "to": "2026-10-31T00:00:00Z"},
    "evidence_from": "2026-10-01T00:00:00Z",
    "match_count": 2,
    "truncated": false,
    "matches": [
      {"started_at": "2026-10-20T09:00:00Z", "due_at": "2026-10-20T17:00:00Z",
       "ended_at": "2026-10-20T21:00:00Z", "evidence": true},
      {"started_at": "2026-10-05T07:00:00Z", "due_at": "2026-10-05T15:00:00Z",
       "evidence": true}
    ]
  },
  "ladder": [
    {"value": 300, "match_count": 75},
    {"value": 600, "match_count": 41},
    {"value": 28800, "match_count": 2},
    {"value": 43200, "match_count": 0}
  ]
}
```

`ladder` is ordered least strict first. The chosen Trigger is the first rung whose
match count is at most `max_matches`. When no rung meets `max_matches`, the strictest
rung is returned with its preview; callers should show the count and let the
person choose a longer duration or stricter operand.

### MCP

`propose_automation_trigger` takes the same request and returns the same
proposal. Its description tells the Agent to choose a threshold before
presenting a detection.

### Ladders

| Solve | Applies to | Candidates |
| --- | --- | --- |
| `for_seconds` | yes/no or text `held_state`, `held_availability` | 5, 10, 15, 30 minutes; 1, 2, 3, 4, 6, 8, 12, 18, 24, 36, 48, 72 hours; 7 days |
| `operand` | `held_state` with exactly one `gt`, `gte`, `lt` or `lte` on a numeric field | Twelve values at two significant figures, evenly spaced from the median of the retained minute extremes to their extreme |
| `deviations` | `held_baseline` | 2.5, 3, 3.5, 4, 5, 6, 8 |

For `operand`, a `gt` or `gte` comparison uses minute minima and ascends from the
median to the maximum minima, because a lower operand is less strict. A `lt` or
`lte` comparison uses minute maxima and descends from the median to the minimum
maxima, because a higher operand is less strict. Rounded duplicates are removed
without reordering.

Solving a value that does not apply is rejected:

| Case | Code |
| --- | --- |
| `for_seconds` on numeric `held_state` | `unsupported_field` |
| `for_seconds` on `held_baseline` | `unsupported_comparison` |
| `operand` on another kind, or with multiple comparisons | `unsupported_comparison` |
| `operand` on a non-numeric field | `unsupported_field` |
| `deviations` on another kind | `unsupported_comparison` |

A proposal needs at least fourteen days of retained evidence in the range, five
matches at the least strict duration or deviation rung, five retained minute
samples for an operand ladder, or five usable Baseline hours for a deviation
ladder. Otherwise it returns `insufficient_history`. A new Entity over the
default retention window therefore has no usable proposal.

## Errors

Both routes and tools share these failures. HTTP uses RFC 9457 problems with a
machine-readable `code`; MCP returns a tool failure with the same code as
`failure_code`. The MCP platform rejects malformed tool arguments with
`invalid_arguments` before the handler runs, so a malformed `trigger`, missing
`solve`, or wrong argument type may report that platform code instead of
`invalid_query`.

| Status | Code | Condition |
| --- | --- | --- |
| 400 | `invalid_query` | Malformed JSON or request shape |
| 404 | `entity_not_found` | Unknown Entity |
| 422 | `invalid_trigger` | The Trigger fails definition validation |
| 422 | `unsupported_trigger_kind` | The Trigger is not a hold kind |
| 422 | `unsupported_field` | The pointer is not a catalogued field, or its type does not fit the comparison |
| 422 | `unsupported_comparison` | Numeric `eq`/`ne`, or an unsupported solve for the kind |
| 422 | `invalid_range` | Empty, inverted, future, or before-retention range |
| 422 | `insufficient_history` | Proposal only: too little retained evidence |
| 422 | `query_limit` | The evidence read exceeds its row bound |
| 500 | `internal_error` | Unexpected failure |

Numeric preview responses include `quantity`, matching history query responses;
operands and Baselines are always canonical units.
