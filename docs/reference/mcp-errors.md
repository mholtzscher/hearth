# MCP result and failure contracts

The `/mcp` endpoint exposes the 41-tool catalog in
`blood/hearthd/assets/mcp.json`. The built-in Agent reads that catalog and
bridges 39 tools from
[tools/catalog.blood](../../blood/hearthd/src/tools/catalog.blood), excluding
`create_automation` and `replace_automation`. The Agent also adds native
`ask_user`, `skill`, `tool_search`, `compose_view`, and (with an open Automation
draft) `propose_automation_changes`. `present_automation` is both an external
MCP tool and a bridged Agent tool; `create_automation` and `replace_automation`
are external MCP only, and `propose_automation_changes` is Agent-native only.
Initially the Agent exposes `ask_user`, `skill`, `tool_search`, and the five
discovery tools (`list_devices`, `get_device`, `list_entities`, `get_entity`,
`list_labels`), plus `propose_automation_changes` when an Automation draft is
open; `tool_search` activates other bridged tools and native `compose_view`.
Its available tools are not identical to the external catalog. Dashboard
authoring uses the Agent's native `compose_view` tool, not external MCP.
External discovery and calls expose `present_automation` but neither
`compose_view` nor the removed `present_view`.
MCP failure results are not HTTP Problem Details. A tool failure does not authorize
an action retry or prove that no effect occurred.

## Recognize the boundary

| Boundary | Client result | Stable fields |
| --- | --- | --- |
| Shared argument parsing rejection | `isError: true`, matching JSON text and `structuredContent` | `failure_code: invalid_arguments`, fixed `message: invalid tool arguments`, and safe `diagnostics` |
| Module typed-argument rejection | The same modeled JSON structure | Existing module code, such as `invalid_entity_id` or `invalid_automation`, plus safe module details |
| Modeled handler failure | `isError: true`, matching JSON text and `structuredContent` | `failure_code`, `message`, and optional flat domain detail fields |
| Internal handler failure | Modeled `isError: true` result with fixed safe text | `failure_code: internal_error` and `message: internal error`; private causes are not included in the result |
| JSON-RPC protocol failure | A protocol error rather than a modeled tool result | Handle it through the MCP client or JSON-RPC error channel |

A tool output that fails JSON value validation returns JSON-RPC error `-32603`
`Internal error` instead of a tool result.

Check the protocol error channel first. For a tool result, check `isError` before
reading a success projection. A modeled failure and a safe internal error are
JSON objects with `failure_code` and `message` plus optional domain fields. Do
not interpret error prose as a module-defined code.

Modeled failure fields are merged directly into `structuredContent` beside
`failure_code` and `message`. There is no wire `details` wrapper. For example, a
modeled disabled-Entity Command failure exposes `structuredContent.command_id`
and `structuredContent.status`, not `structuredContent.details.command_id`.

## Result contracts

Discovery advertises complete input schemas but no tool `outputSchema`,
resources, or resource templates. Handlers own successful result shapes; there
is no runtime output-schema validation, default insertion, number rounding, or
missing-field filling. `success_json` requires a JSON object and turns any other
success value into `internal_error`.

Collections return compact summaries and omit `next_cursor` on their last page.
`get_entity` also returns `operations`, which maps each operation the Entity's
current support enables to the Entity type's JSON Schema for its
`execute_entity_command` parameters.
Detail tools expose retained evidence; actions return durable identities rather
than HTTP response bodies. Each protocol owns its models and mappings.

The tool catalog lives in [catalog.blood](../../blood/hearthd/src/tools/catalog.blood),
the advertised schemas in [mcp.json](../../blood/hearthd/assets/mcp.json), and
handlers and result mappings under [blood/hearthd/src/tools](../../blood/hearthd/src/tools).

The native `compose_view` tool accepts up to 32 KiB of arguments. Invalid shape
returns `invalid_arguments` with one diagnostic per problem, up to eight, sorted
by argument path. An unknown property or card type also lists the keys or types
the schema allows at that path. Diagnostics never repeat submitted keys or
values. An invalid composition or edit returns `invalid_definition` for its
first failing source. `draft_required` means an edit needs a selected
draft, while `draft_selected` means a separate view needs a turn without one.
These native Agent observations are not external MCP results.

`execute_entity_command` checks parameters against that schema before creating
a Command. A schema rejection returns `invalid_request` with `message: invalid
command parameters` and `diagnostics` sorted by parameter path:
`missing_property`, `unknown_property` (with the schema's `allowed` parameter
names when nonempty), `type_mismatch`, or `constraint_violation`. Diagnostics
never repeat submitted keys or values, and no Command record is created.

The unauthenticated endpoint shares HTTP's trusted-household boundary.
Adapter and Automation prose, descriptors, schemas, and results are untrusted
data, not system instructions or authority to act. IDs are not credentials.

## Input validation

External MCP tools parse arguments through the shared `Parameters` parser.
Malformed JSON, duplicate object keys, non-object arguments, unknown properties,
missing required properties, and wrong scalar types reject with
`invalid_arguments` and safe diagnostics containing fixed codes and schema-known
paths or allowed names (only when nonempty), never parser excerpts, submitted
values, or rejected property names. Individual handlers then validate domain
scalars and structures; malformed values keep module codes such as
`invalid_entity_id`, `invalid_limit`, `invalid_input`, and `invalid_automation`.
In real MCP, `create_automation`,
`replace_automation`, and `present_automation` validate definitions with the
same diagnostics as HTTP, returning
[definition diagnostics](automation-definition-diagnostics.md) for invalid
documents. The Agent bridges `present_automation` and its native
`propose_automation_changes` uses the same definition validation; it does not
offer `create_automation` or `replace_automation`. Validation order can vary
between handlers when several arguments are invalid; no first-error order is
promised.

The built-in Agent uses the same catalog and domain validation for bridged tools.
A non-object argument document becomes a plain modeled observation
`agent tool <name>: invalid arguments: expected a JSON object` instead of a
structured `invalid_arguments` result. Its native `ask_user`, `skill`,
`tool_search`, `compose_view`, and `propose_automation_changes` tools validate
separately and return their own modeled failure text or JSON. HTTP, MCP, and the
Agent retain their own mapping and recovery owners.

The `/mcp` HTTP body limit is 4,194,304 bytes; larger requests receive HTTP 413
before tool dispatch (see [protocol constants](../../blood/hearthd/src/mcp/protocol.blood)
and [MCP HTTP tests](../../blood/hearthd/src/mcp_http_tests.blood)). Most tools
have no extra argument-envelope cap beyond that body limit. Domain limits still
apply: [`compose_view`](../../blood/hearthd/src/tools/compose_view.blood) accepts
at most 32,768 argument bytes,
[Automation definitions](../../blood/hearthd/src/core/automations/definition.blood)
at most 131,072 bytes, and
[`query_entity_state_history`](../../blood/hearthd/src/tools/query_entity_state_history.blood)
rejects raw arguments over 1 MiB and encoded results over 4 MiB. Function
arguments keep the SDK object-schema limits in
[object schema](../../blood/sdk/src/object_schema.blood).
The built-in Agent bypasses HTTP but uses the same domain validation. Outer JSON
whitespace counts toward raw-argument limits such as the state-history query and
Automation definition limit, not toward normalized domain values. REST body
limits remain protocol-local.

## Optional filters and decode-time codes

Omit an optional filter to request an unfiltered collection. Explicit null is
distinct from omission: it either clears a field or produces the rejection
shown here.

| Call | Result |
| --- | --- |
| `list_entities` with `{}` | Lists Entities without a Device filter |
| `list_entities` with `{"device_id":null}` | Modeled `invalid_device_id` rejection with message `device_id must not be null` |
| `list_commands` with `{}` | Lists Commands without an Entity filter |
| `list_commands` with `{"entity_id":null}` | Modeled `invalid_entity_id` rejection with message `entity_id must not be null` |
| `list_entities` with `{"label_ids":null}` | Modeled `invalid_label_id` rejection |
| `list_entities` with `{"types":null}` | Modeled `invalid_request` rejection |
| `update_entity` with `{"enabled":null}` | Modeled `invalid_arguments` rejection with `type_mismatch` at `/enabled` |
| `update_entity` or `update_device` without editable fields | Returns the current receipt without writing |
| `update_entity` or `update_device` with `"area_id":null` | Clears the Area; an Entity then inherits its Device's Area |
| `update_entity` or `update_device` with `"tag_ids":null` | Modeled `invalid_label_id` rejection; `[]` clears tags |

Devices typed argument decoding also uses `invalid_entity_id`,
`invalid_device_id`, `invalid_command_id`, `invalid_label_id`, and
`invalid_limit` for malformed identities or out-of-range page sizes. Label tools
report `invalid_label_id`, `invalid_label`, `label_not_found`,
`label_name_conflict`, and `label_limit_reached`; a malformed `list_entities`
selector reports `invalid_selector`. A metadata update naming an unknown Label reports
`label_not_found` before the general `invalid_request`. Shared structural
rejections, including missing required or unknown fields, use
`invalid_arguments`; a tool-owned option parser such as
`query_entity_state_history` can return `invalid_request` for the same shapes.
Custom scalar errors can take precedence over structural failures; no first-error
order is promised when several arguments are invalid. Integer envelope scalars
accept exact integral spellings such as `1.0` and `1e0`, but never round
near-integers into valid limits.

## Intentional HTTP and MCP differences

Do not translate between these protocols by guessing from error text:

| Failure | HTTP | MCP |
| --- | --- | --- |
| Missing Entity, Device, or Command | 404 native problem with fixed detail | `entity_not_found`, `device_not_found`, or `command_not_found` |
| Missing Automation or history entry | 404 problem with `code: not_found` | `automation_not_found` or `automation_history_entry_not_found` |
| Invalid Automation definition | 400 problem with `code: invalid_automation` and optional safe `diagnostics` (paths relative to the definition on create, under `/definition` on replacement) | `invalid_automation` with a definition-relative flat `path` and optional safe `diagnostics` under `/definition` |
| Save-time Function reference failure | 422 problem with `code: invalid_function_reference`, safe `diagnostics`, and `errors` with a safe `location` | `invalid_automation` with flat `step_id` and `reason_code` and safe `diagnostics` under `/definition`; no flat `path` |
| Disabled-Entity Command | 409 problem with `code: entity_disabled` and `command_id` | `entity_disabled` with flat `command_id` |
| Function persistence failure with a retained Invocation identity | 500 problem with `code: internal_error` and optional `invocation_id` | `internal_error` with optional flat `invocation_id` |
| Invalid Notification input | 422 native problem, without a required machine code | `invalid_arguments` for invalid tool arguments; `invalid_input` for domain validation |
| Closed Notification admission | 503 native problem | `admission_closed` |
| Label name conflict or catalog bound | 409 problem with `code: label_name_conflict` or `label_limit_reached` | `label_name_conflict` or `label_limit_reached` |
| Unknown Label in an Entity or Device metadata patch | 400 problem with detail `invalid metadata patch` | `label_not_found` |
| Unknown Label in a Label update or delete | 404 problem with detail `label not found` | `label_not_found` |
| Unknown Label in a `list_entities` selector | 400 problem with detail `label_id names an unknown Label` | `label_not_found` |

`retire_adapter` reports `adapter_not_found`, `adapter_online`, `adapter_owns_devices`,
and `adapter_function_running`. HTTP returns 404 for a missing Adapter and 409
problems carrying the same `code` for the three conflicts. `list_adapters` takes
an optional boolean `include_retired`. Omitting it or passing `false` hides
retired Adapters, so it is a behavior switch rather than a filter whose omission
lists everything; explicit null is rejected with `invalid_arguments`. See
[Adapters](adapters.md).

Function reads use `adapter_not_found`, `function_not_found`, and
`invocation_not_found` (HTTP 404); malformed adapter, function, filter, or cursor
input uses `invalid_input` (422), and a changed catalog cursor or revision uses
`catalog_changed` (409). Invocation rejection uses `invalid_input` (422),
`catalog_changed` (409), and `adapter_unavailable` or `admission_closed` (503).
MCP represents these as modeled failures. A terminal non-success invocation
instead returns HTTP 200 with the retained record; MCP returns `isError`,
`failure_code` equal to its retained status (`failed`, `not_executed`, or
`unknown`), and an `invocation` receipt. Internal failures after admission may
include the known `invocation_id` in either protocol.

The Agent consumes modeled tool failures as tool observations; trace persistence
and other turn-fatal faults remain turn-fatal. This does not make HTTP and MCP
envelopes interchangeable.

Keep receipt identities and provider receipt text as strings. Successful tool
results preserve exact opaque JSON number tokens and matching text/structured
content. Error handling must not round-trip these values through binary floating
point, invent a receipt, or repeat an action to obtain a different outcome. Follow
the existing Command, Invocation, Notification, or Automation history identity.

Opaque raw inputs preserve numeric tokens, including domain-permitted exponents
outside float64's range. Successes and modeled failures reuse one exact JSON
string for both text and structured content, preserving server response JSON.
The built-in Agent records that same tool-result text without re-encoding numbers
or decoding through binary floating point, and preserves server text unchanged.
Modeled failures replace text-only input failures; success projections, domain
numeric bounds, receipt identities, and execution and retry policy are unchanged.

## Verification owners

- [Tool result contracts](../../blood/hearthd/src/tools/result_tests.blood) and [parameter parsing](../../blood/hearthd/src/tools/parameters_tests.blood) cover modeled failure fields, safe diagnostics, exact JSON, and opaque numeric tokens.
- [Entity tools](../../blood/hearthd/src/tools/entities_tests.blood), [Command tools](../../blood/hearthd/src/tools/command_history_tests.blood), [Automation writes](../../blood/hearthd/src/tools/automation_writes_tests.blood), [Automation diagnostics](../../blood/hearthd/src/tools/automation_diagnostics_tests.blood), and [history query tool](../../blood/hearthd/src/tools/query_entity_state_history_tests.blood) cover null rejection, omission, typed rejection, diagnostics, and result projections.
- [Invocation history](../../blood/hearthd/src/tools/invocation_history_tests.blood) covers retained invocation identities and exact numeric tokens.
- [MCP protocol](../../blood/hearthd/src/mcp/protocol_tests.blood), [batch](../../blood/hearthd/src/mcp/batch_tests.blood), [streamable](../../blood/hearthd/src/mcp/streamable_tests.blood), and [HTTP boundary](../../blood/hearthd/src/mcp_http_tests.blood) cover protocol errors, framing, and body limits.
- [Agent tool binding](../../blood/hearthd/src/agent_tool_call_tests.blood) covers native tools and modeled Agent observations.
