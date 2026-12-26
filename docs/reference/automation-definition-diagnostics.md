# Automation definition diagnostics

Definition-save diagnostics describe a rejected request, not a failed Run. They
never include expression source, operand/argument values, or raw dependency text.

## HTTP and MCP outcomes

HTTP Automation create and replace keep their existing statuses and top-level
codes. Structural definition errors return HTTP 400 with problem code
`invalid_automation` and may include safe `diagnostics`. Save-time Function
reference errors return HTTP 422 with problem code `invalid_function_reference`,
safe `diagnostics`, and an `errors` entry. Other save failures keep their
existing codes. An empty request body returns HTTP 400 with detail
`request body is required`. Malformed JSON returns HTTP 422 with detail
`validation failed`, an `errors` entry whose `location` is `body`, and no
`value` member. A replacement with a missing, null, or `<1` `expected_revision`
returns HTTP 400 with code `invalid_revision` and detail
`expected_revision must be at least 1`. With a valid revision, a missing
`definition` member returns HTTP 400 with code `invalid_definition` and detail
`definition body is required`. An unknown Automation returns HTTP 404, and a
stale revision returns HTTP 409.

Real MCP definition checks (`create_automation`, `replace_automation`, and
`present_automation`) return modeled `invalid_automation` failures with safe
`diagnostics` for invalid definitions and Function references. A Function
reference failure also carries flat `step_id` and `reason_code` fields and no
flat `path`. The built-in Agent bridges `present_automation` from the same
catalog and adds native `propose_automation_changes` when an Automation draft is
open; the native tool returns the same definition diagnostics for a rejected
draft edit. The Agent does not call `create_automation` or `replace_automation`.
Invalid tool arguments instead use `failure_code: "invalid_arguments"`.

## Diagnostic entries

HTTP problems may contain `diagnostics`. Modeled MCP failures may contain the
same-named member in `structuredContent`, with matching JSON text in the tool
content. Each entry has:

| Member | Meaning |
| --- | --- |
| `code` | Fixed classification such as `invalid_definition`, `unknown_kind`, `unknown_property`, `missing_property`, `invalid_condition`, `expression_type`, `expression_limit`, `expression_value_invalid`, or a Function reference reason code |
| `path` | JSON Pointer relative to the complete request body or tool argument object; the empty string identifies its root |
| `step_id` | Optional validated owning Step identity |
| `condition_id` | Optional validated failing Condition identity, not an ancestor's identity |
| `span` | Optional `{start,end}` range in the decoded expression string, not in its JSON encoding |
| `allowed` | Optional schema-defined values accepted at `path`: the `kind` values for a missing or unknown kind, or the property names of an object with an unknown property |

A structural `invalid_automation` rejection may include multiple safe entries,
for example one `missing_property` entry per missing required member or one
`unknown_property` entry per failing sibling. Diagnostic order is unspecified.
The first entry does not indicate priority; clients should use each entry's
`path` and `code`.

Typed definition decoding and normalization run first, so a typed failure can
reject a definition before structural diagnostics are produced or limit them to
an unlocated failure. Some unlocated rejections have no `diagnostics` member at
all. Reference failures other than Function references, such as a missing Entity
or Notification destination, return plain `invalid_automation` without
diagnostics. Not every validation failure yields an entry.

Steps, Triggers, and Conditions are selected by `kind`. A value with a missing
or unsupported `kind` reports `missing_property` or `unknown_kind` at its `kind`
member with the kinds that union accepts. A value with a supported `kind` is
explained by that kind's schema alone, not by every alternative. For example,
`{"id":"route","kind":"branch",...}` as the first Step of an HTTP create reports:

```json
{"code":"unknown_kind","path":"/steps/0/kind","allowed":["command","if","choose","delay","notification","function","set_variables","read_state","sub_automation"]}
```

Replacement and MCP definition paths add the `/definition` prefix.

Span offsets are **zero-based UTF-8 byte offsets**, with an inclusive `start` and
exclusive `end`. They are not Unicode character offsets or JavaScript UTF-16
offsets. For example, the unexpected `)` in `'私' + )` occupies bytes `[8,9)`.
JSON `\u79c1` escaping does not change those decoded-string offsets. A located
empty range is distinct from an unlocated failure; the latter omits `span`.

`expression_type` includes the Blood expression compiler's syntax and type
rejection; it is not a new parser taxonomy. Unlocated failures do not acquire
invented source ranges. Unknown property names and invalid variable/Condition
identifiers are not echoed. Schema diagnostics stop at the safe containing
structure when necessary: an unknown property reports `unknown_property` at its
containing object, with that object's declared property names in `allowed`.
`missing_property` paths name a schema-required member, which is never caller
input.

## Function reference failures

Save-time Function reference checks use retained Adapter discovery without an
active Adapter runtime. They reject a missing Adapter, a missing Function, a
changed declared contract fingerprint, or literal `arguments` that are not an
object accepted by the retained Function descriptor's declared input schema.
These failures use fixed reason codes:

| Reason code | Meaning |
| --- | --- |
| `adapter_not_found` | Retained discovery has no matching Adapter |
| `function_not_found` | The Adapter has no matching Function |
| `function_contract_changed` | The Step fingerprint differs from the retained descriptor |
| `invalid_function_arguments` | Literal `arguments` do not match the retained input schema |

Expression `arguments_expr` validates the static reference and fingerprint
without evaluation; its resolved arguments are validated before invocation.

HTTP returns 422 problem `invalid_function_reference` with `detail`
`invalid automation Function reference`, a `diagnostics` entry whose `code` is
the reason code and whose `path` is the owning Step (`/steps/0` on create,
`/definition/steps/0` on replacement), and an `errors` entry with a safe
message naming the Step and reason code, such as `step lookup: adapter_not_found`,
and a `location` derived from the same path, for example `body.steps[0]` on
create or `body.definition.steps[0].then[0]` on replacement. The response does
not include submitted argument values, fingerprints, or dependency details in
its diagnostics or errors.

MCP returns `failure_code: "invalid_automation"` with `message`
`invalid automation Function reference`, flat `step_id` and `reason_code`, and
`diagnostics` whose entry path is under `/definition`. This Function failure
has no flat `path` field. The built-in Agent's bridged `present_automation` and
native `propose_automation_changes` return the same modeled failure for a
rejected definition or draft edit.

## Request envelopes

| Boundary | Example diagnostic path |
| --- | --- |
| HTTP create | `/conditions/children/0` or `/steps/0/conditions/expr` |
| HTTP replacement | `/definition/conditions/children/0` or `/definition/steps/0/conditions/expr` |
| Real MCP `create_automation`, `replace_automation`, or `present_automation` | `/definition/conditions/children/0` or `/definition/steps/0/conditions/expr` |
| Agent-native `propose_automation_changes` | `/definition/steps/0/then/0` |

HTTP create diagnostic paths are relative to the definition request body.
Replacement paths and MCP or Agent definition paths begin with `/definition`.

Definition diagnostics in MCP output merge beside `failure_code` and `message`
in `structuredContent`; there is no wire `details` wrapper. The same JSON is
also published as text in the tool content. For structural failures, MCP also
carries one flat `path` relative to the definition object, while each
`diagnostics[].path` addresses the full tool argument object under `/definition`.
A Function reference failure instead carries flat `step_id` and `reason_code`
and no flat `path`. Tool-argument failures use
`failure_code: "invalid_arguments"` and the same `diagnostics` member with
parameter codes such as `invalid_json`, `type_mismatch`, `missing_property`,
`unknown_property`, and `constraint_violation`; `unknown_property` may include
`allowed` parameter names. The MCP tools advertise the canonical definition
schema and validate submitted definitions through the same Blood parser and
reference checks as HTTP. Original envelope and canonical-document byte limits
apply before normalization.

For example, a modeled MCP syntax failure can contain:

```json
{
  "diagnostics": [{
    "code": "expression_type",
    "path": "/definition/steps/0/conditions/expr",
    "step_id": "branch",
    "condition_id": "syntax",
    "span": {"start": 8, "end": 9}
  }],
  "failure_code": "invalid_automation",
  "message": "invalid automation request",
  "path": "/steps/0/conditions/expr"
}
```

An HTTP create Function reference failure can contain:

```json
{
  "type": "about:blank",
  "title": "Unprocessable Entity",
  "status": 422,
  "detail": "invalid automation Function reference",
  "code": "invalid_function_reference",
  "diagnostics": [{
    "code": "adapter_not_found",
    "path": "/steps/0",
    "step_id": "lookup"
  }],
  "errors": [{
    "location": "body.steps[0]",
    "message": "step lookup: adapter_not_found"
  }]
}
```

## Runtime evidence stays separate

These diagnostics do not change persisted schemas or retained history. Runtime
failures continue to use fixed codes and logical `field`/`condition_id` targets
within their existing Step/decision envelopes. No source path, byte span,
replay, retry, history rewrite, or new endpoint is introduced.

The diagnostic types and schema inspection are in
[definition diagnostics](../../blood/hearthd/src/core/automations/definition_diagnostics.blood),
Function reference checks in
[function references](../../blood/hearthd/src/core/automations/function_references.blood),
entry rendering in
[definition diagnostics presentation](../../blood/hearthd/src/presentation/definition_diagnostics.blood),
HTTP mapping in
[HTTP automation diagnostics](../../blood/hearthd/src/api/automation_diagnostics.blood),
and MCP mapping in
[Automation tool errors](../../blood/hearthd/src/tools/automation_errors.blood).
