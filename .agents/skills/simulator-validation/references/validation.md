# Scripted scenarios and validation

Resolve repository paths from the worktree root. Configuration uses explicit
`kind: simulator` Adapter instances in one `hearthd` config. The parsers and
runtime live in `blood/hearthd/src/simulator/`; Core still owns canonical IDs,
validation, State, Commands, notifications, Functions, and history. See
`configs/scripted.simulator.yaml` for the full validation inventory.

## Scripted configuration

`mise run simulator-start` always runs `configs/scripted.simulator.yaml`.
`scripts/simulator-start` takes no arguments and has no custom config path. The
managed stack runs the shipped preset plus four separate fault Adapters. The
SDK supports 25 built-in Entity types. The preset's `sim-healthy` profile covers
21 of them (113 Entities) and omits `hearth.colorrgb/v1`, `hearth.lock/v1`,
`hearth.mediaplayer/v1`, and `hearth.textsensor/v1`.
For a custom scenario, use a separate `hearthd` configuration and process on its
own loopback port and SQLite path:

- Declare each Adapter with explicit `kind: simulator`, unique `adapter_id`, and
  `settings` containing only `devices`, `notifications`, or `functions`.
- Set `http_addr` to numeric loopback (`127.x.x.x:port` or `[::1]:port`). A
  configuration containing a simulator Adapter rejects hostnames, wildcards,
  and non-loopback listeners before startup.
- Pass `--create` only when `sqlite_path` does not exist. Reopening an existing
  path omits `--create`.
- Read simulator controls at `/v1/sim/` on that process's listener. There is no
  separate control port. Do not add a second simulator process to the managed
  stack.

`settings: {}` selects the built-in two-Device profile: `simulated-light` with
a power Entity and `simulated-garage-door` with a cover Entity. Any non-empty
`settings` mapping needs at least one of `devices`, `notifications`, or
`functions`. The minimal `configs/simulator.example.yaml` declares one
`kind: simulator` Adapter with one power Entity and the same unused loopback
Agent endpoint.

Each Device has a unique `binding_key` within its Adapter (binding keys can
repeat across Adapters), `name`, `kind` (`light`, `relay`, `sensor`,
`air-purifier`, `lock`, `cover`, or `thermostat`), and 1 to 64 `entities`.
Each Entity has a Device-local unique `key`, `name`, built-in `type`, and
type-correct `support`. Copy support shapes and canonical units from
`configs/scripted.simulator.yaml`.

Configuration loading validates Device and Entity declarations before the
process listens; a bad Device or Entity fails startup before registration.

### State sequences

Inside a Device's `entities` list:

```yaml
- key: temperature
  name: Temperature
  type: hearth.temperature/v1
  support: {state: {}, operations: {}}
  initial: 21500
  outputs: {interval: 2s, values: [21500, 21600, 21400]}
```

- State Entities require a valid `initial`, even with an output sequence.
- A multi-value `values` list requires a positive duration string such as `2s`.
  Empty or single-value lists publish once and need no interval.
- With values, `values[0]` publishes at startup when the Entity is available.
  Multi-value sequences then advance and loop every positive interval. An
  `available: false` Entity skips startup publication and keeps its output
  schedule disarmed until availability is restored.
- Without outputs (or with no values), an available State Entity publishes
  `initial` once and stays silent.
- Single-value sequences publish only once; use `[21500, 21500]` for repeated
  identical Observations.
- `source_time_offset` shifts `source_updated_at` and `received_time_offset`
  shifts `adapter_received_at` on every Observation for that Entity. Core
  records its own receipt time. Unset source offset leaves the source timestamp
  omitted; unset receive offset uses the current adapter acquisition time.
- Temperature uses integer milli-Celsius, not degrees Celsius. Other types have
  their own support, units, ranges, and scalar or object shapes.
- Test threshold crossings, repeated equal values, and boundaries separately.
  Configuration and control values are schema-validated; this does not inject
  malformed transport input. Core still enforces support-dependent semantic
  constraints.

### Command behaviors

On a controllable Entity whose support advertises `set`:

```yaml
commands:
  set: {behavior: accept-and-publish, apply_parameters: true}
```

| Behavior | Expected experiment |
| --- | --- |
| `accept-and-publish` (default) | Accept and publish a Command-linked refresh; observed Commands become `satisfied` only with matching evidence |
| `accept-no-publish` | Accept without outcome Observation; observed Commands finish `outcome_timeout`; dispatch-only operations such as cover stop or action trigger complete on acceptance |
| `reject`, optional `reason` | Reject the Command; durable history records `rejected` with failure code `upstream_rejected` |
| `accept-and-publish`, `apply_parameters: false` | Republish unchanged State; test no-op or mismatched evidence |
| `accept-and-publish`, `mark_available: true` | Re-report availability before applying; start with `available: false`, dispatch, expect available State and a `satisfied` Command. Invalid with `reject` and cannot repair an unhealthy Adapter. |

`apply_parameters` defaults to true for accepted publishing Commands. It applies
only typed setters to an existing State: power `set`; light brightness and
temperature, with temperature preserving `active`; thermostat `set_target`,
`set_range`, `set_mode`, `set_fan_mode`, and `set_humidity`; and setting
numeric value, enumeration, and lock setters. Color coordinates, media
controls, cover position and stop, choices, and triggers leave scripted State
unchanged. A missing State produces no Observation; an incompatible existing
State stays unchanged. Preconfigure or control-publish full State for these
types and test refresh against it; unchanged simulator output is not
necessarily a Core regression.

For stateless `hearth.enumaction/v1`, use `initial: {}` and supported `trigger`
names. Expect `dispatched`, not `satisfied`, and Core State `null`.
`accept-no-publish` does not imply timeout for acceptance-completed operations.
Synthetic dispatch makes no claim about physical effects. For stateless actions,
prefer `accept-no-publish`; the default `accept-and-publish` or an explicit
control publish emits an Observation that Core records as rejected
`invalid_value`. Inspect that with `state/history?disposition=rejected`; it does
not invalidate trigger dispatch.

### Health and availability

Device health defaults to `healthy`. Use
`health: "unhealthy:hearth.external_system_unavailable"` for Adapter-wide
unhealthy health; unhealthy Devices reject Commands before acceptance. One
unhealthy Device makes the whole Adapter unhealthy; isolate it from happy-path
Commands.

Entity availability defaults to available. Use `available: false` with a valid
`availability_reason` to test advisory unavailability separately. An
unavailable Entity publishes no startup State and keeps its output schedule
disarmed; repair it with a `mark_available` Command and expect available State
plus a `satisfied` Command. An explicit control publish can still record State
while availability stays unavailable. State does not imply availability. For an
unhealthy Device whose Entities should read effectively unavailable in Core, add
`omit_availability_when_unhealthy: true` so no Entity availability report is
sent; the field requires unhealthy health and fails configuration otherwise.
The control API cannot change health or availability; change the configuration
and restart the process for a new report. Reason codes must use the `hearth.`
or `adapter.` namespace, for example
`adapter.simulated-unavailable-light.measurement_stale`. Preserve identities
and data for recovery experiments.

### Entity Events

```yaml
- key: events
  name: Events
  type: hearth.enumevent/v1
  support: {state: {}, operations: {}, events: {names: [single_press, double_press]}}
  outputs: {interval: 2s, values: [single_press, double_press]}
```

Event sources take no initial value. Omit outputs for manual-only events.
Names must be advertised in support. Event-source Core State stays `null`;
verify Entity Event history rather than State history.

## Drive input and assert Core evidence

Run these examples in one noninteractive Bash script with `set -euo pipefail`
so a failed request or assertion stops later mutations. Simulator controls and
Core share `$SIM_CORE_PORT`. Each ordinary HTTP request has a two-second timeout;
polling allows at most 30 attempts with a one-second sleep, a budget of about
90 seconds. The synchronous Command request has a separate 60-second timeout.
After a failure, inspect saved evidence before sending further input. A timed-out
POST may have taken effect; do not blindly retry it.

```sh
set -euo pipefail
run_dir=.data/simulator-stack
core_url="http://127.0.0.1:$(mise env --json | jq -er .SIM_CORE_PORT)"
sim_url="$core_url"
curl -fsS --max-time 2 "$sim_url/v1/sim/entities" >"$run_dir/sim-entities.json"
# Default preset identities; adjust keys for your custom Device list.
power_id=$(jq -er '.[] | select(.adapter_id == "sim-healthy" and .binding_key == "simulated-light" and .key == "power") | .entity_id' "$run_dir/sim-entities.json")
curl -fsS --max-time 2 "$core_url/v1/adapters/sim-healthy"
curl -fsS --max-time 2 "$core_url/v1/entities/$power_id"
```

Never invent canonical Entity IDs or reuse them across databases. Pause output,
set a baseline, and wait for Core to record it before the Command:

```sh
curl -fsS --max-time 2 -X POST "$sim_url/v1/sim/entities/$power_id/pause"
curl -fsS --max-time 2 -X POST "$sim_url/v1/sim/entities/$power_id/publish" \
  -H 'content-type: application/json' -d '{"value":false}' >"$run_dir/power-baseline-publish.json"
baseline_id=$(jq -er '.observation_id' "$run_dir/power-baseline-publish.json")
for attempt in $(seq 1 30); do
  if curl -fsS --max-time 2 "$core_url/v1/entities/$power_id" \
      | jq -e --arg id "$baseline_id" '.state.observation_id == $id and .state.canonical == false' >/dev/null; then break; fi
  sleep 1
done
curl -fsS --max-time 2 "$core_url/v1/entities/$power_id" | jq -e --arg id "$baseline_id" '.state.observation_id == $id and .state.canonical == false'
```

If the final assertion fails, stop and diagnose rather than sending the Command.
Pause stops only scheduled output; it does not block this explicit publish or
the Command. Pause can race an in-flight publish, so confirm the baseline has
settled. Manual publish does not reposition the sequence index; resume continues
at its next scripted value, not after the manually injected value.

```sh
command_status=$(curl -sS --max-time 60 -w '%{http_code}' -D "$run_dir/command.headers" \
  -o "$run_dir/command.json" -X POST "$core_url/v1/entities/$power_id/commands" \
  -H 'content-type: application/json' \
  -d '{"operation":"set","parameters":{"value":true}}')
[ "$command_status" = 200 ] || { cat "$run_dir/command.json" >&2; exit 1; }
command_id=$(jq -er '.command_id' "$run_dir/command.json")
curl -fsS --max-time 2 "$core_url/v1/commands/$command_id" >"$run_dir/command-result.json"
jq -e --arg id "$command_id" '.id == $id and .status == "satisfied"' "$run_dir/command-result.json"
curl -fsS --max-time 2 "$core_url/v1/entities/$power_id/commands"
curl -fsS --max-time 2 "$core_url/v1/entities/$power_id/state/history?limit=50"
curl -fsS --max-time 2 "$core_url/v1/entities/$power_id"
```

The Command POST deliberately omits `--fail` so HTTP error responses are saved.
This healthy-Adapter example requires HTTP 200 and a durable `satisfied` result.
The shipped `sim-rejecting` profile returns HTTP 502 on a rejected Command; the
`sim-timeout` profile returns HTTP 504 after its Command deadline. For rejection
or timeout scenarios, change those assertions to the expected HTTP status and
Command outcome before running. Inspect the saved response status/body and get
the Command ID from the actual response or history. Read
`GET /v1/commands/<command_id>` for its durable terminal result. Save evidence
including expected failure responses. HTTP status, adapter acceptance, simulator
snapshots, and changed State alone do not prove the intended Command outcome.
Keep scripts paused for timeout or rejection checks so unrelated Observations
cannot confuse the experiment.

```sh
curl -fsS --max-time 2 -X POST "$sim_url/v1/sim/entities/$power_id/resume"
```

For Entity Event injection, use the exact-ID publication and polling example in
`http-control.md`. Control success means publication, not Core acceptance. Save
the publish response's `observation_id` or `event_id` and poll with a deadline
for that exact ID and its recorded disposition. For automation changes,
configure through Core's current API, inject input, and inspect Run or Skip
history; Run detail carries `executions`, and a published event alone does not
prove execution.

If Device Facts matter, subscribe to Core's live SSE stream before input:

```sh
core_port=$(mise env --json | jq -er .SIM_CORE_PORT)
timeout 30s curl -fsS -N "http://127.0.0.1:$core_port/v1/debug/device-facts/stream"
```

Run this capture in a separate terminal before driving input. `timeout` exits
with status 124 when the 30-second capture window expires; that is expected.
Every connection starts with `event: gap` and reason `connected`; Core ignores
`Last-Event-ID` and does not replay history. If a client falls behind, Core
sends another `event: gap` with reason `overflow` before resuming live. Facts
carry a process-local `sequence`, `received_at`, `report_id`, `entity_id`, and
`body` with `kind: reading` or `kind: event`; readings include disposition,
value, and optional previous value. Only first-seen accepted reports, including
unchanged readings, produce Facts, while live delivery can contain gaps. Command
lifecycle is not a Fact family. Durable HTTP State, Event, and Command history
remain authoritative.

## Process restart and recovery

There is no separate simulator process or broker, so there is no Core-only
outage or offline input backlog. Stopping `sim-core` stops Core, all Adapters,
and simulator controls together; publications sent while it is stopped have no
route and are not queued. For a managed restart, use
`mise daemons stop sim-core` and `mise daemons start sim-core` against the same
storage. Do not delete storage, pass `--create` for an existing database, or
start another process on the same SQLite path.

After restart:

- Entity IDs, destination IDs for the same Adapter and key, retained
  State/history, Commands, completed Runs, and terminal notification or Function
  evidence persist in SQLite.
- In-memory simulator state resets: pause flags, destination behavior
  overrides, script positions and tickers, capture windows, and held requests.
  Startup republishes configured startup values for available Entities with
  fresh report IDs, while earlier State and history remain. Destination behavior
  returns to the configuration defaults.
- Startup recovery marks abandoned running Notification Attempts and Function
  Invocations `unknown/core_restarted` and interrupts running Runs. A graceful
  stop can settle or interrupt admitted work itself; inspect the retained
  reason instead of assuming `core_restarted`. No restart replays or resends an
  effect. Captures reset to empty; Core's notification and invocation history
  remains authoritative.
- Each Adapter registers a new Function catalog revision and runtime. Stale
  revisions return 409 `catalog_changed`; rediscover functions after restart.
- `/readyz` can succeed before all Adapters register or initial Observations
  settle. Wait for Entity inventory, Adapter health, destinations, and expected
  State separately.

Managed restart is a graceful lifecycle check, not a process-crash cut. Do not
claim precise crash-persistence or indefinite no-resend guarantees from it;
deterministic crash/recovery checks live in `blood/tests/household.py` and
`blood/tests/interrupted.py`.

## Validate notifications and Automations

The checked-in `blood/tests/simulation_controls.py` and
`blood/tests/simulator_journey.py` cover the five profiles, publication IDs,
live Facts, Commands, held notification and Function release, and readiness.
For a manual notification run on the managed stack:

1. Save every changed control before mutation: record each Entity's pause state
   and each destination's behavior. Pause unrelated scheduled output. Use a
   unique marker in every temporary Automation name and record its exact
   definition before POST.
2. Discover button, power, destination, and event IDs from Core and control
   endpoints. Keys are not IDs. Do not reuse IDs across databases.
3. Create a temporary Automation through Core's current API with a selected
   `entity_event` trigger such as `single_press`, an unselected trigger such as
   `double_press`, a notification Step to the chosen destination, and a
   conditional Command Step. Save the returned ID and revision.
4. For each destination behavior, set it through the control `PUT`, save the
   previous behavior, and save the per-Adapter capture cursor from metadata
   `latest_sequence` before input. If a Command Step follows, establish a false
   power baseline by control publish and exact Observation ID, not by snapshot
   value alone.
5. Inject the selected event through control publish, then verify its
   `event_id` is `accepted` in Core event history. Find the Run or Skip whose
   `cause.fact.event_id` matches. Run detail's sparse `executions` carries
   notification evidence with `attempt_id` and `outcome`; reached Command
   evidence carries `verified_command_id`, which must match
   `/v1/commands/{id}`. The unselected trigger produces no Attempt, capture, or
   Command execution. Accepted permits the Command; rejected, not_sent, or
   unknown stops before it.
6. For a held destination, wait for the captured `attempt_id` with
   `finished_at: null`, confirm Core's Run and Attempt are still running, release
   that same Attempt once, then require terminal Core evidence for it and one
   capture for the send. An explicit release can advance a following Command, so
   use it only for the intended success proof. While that Automation is running,
   a second selected event records an `automation_busy` Skip and creates no
   second Attempt or capture.
7. For Attempt counts, follow Core pagination with `next_cursor`. For capture
   counts, query one Adapter with `after_sequence` set to the saved cursor,
   follow pages until `has_more == false`, and reject completeness if
   `highest_dropped_sequence` exceeds the cursor. A capture proves handler
   receipt, not delivery; read Core's Attempt outcome.
8. If an assertion fails mid-scenario, do not release incomplete held Attempts
   for cleanup or retry an ambiguous POST. Let the Attempt expire under its
   original ten-second work deadline, follow Attempt/Run evidence by exact IDs
   with a bounded wait, and record unresolved failures; do not promise a
   particular terminal outcome from timeout. Clean up only owned inactive
   Automations at their verified revision, restore saved destination behaviors
   and Entity pause states, and record cleanup errors. If a create response is
   lost, do not retry POST: discover exact recorded definitions across all pages,
   preserve unrelated names, and refuse to delete a changed definition. Report
   unresolved ambiguous creates as cleanup errors.

## Native function scenario

The checked-in `sim-healthy` Adapter registers five Functions. Validate the
Core Function boundary without a vendor adapter or an MQTT broker:

1. `mise run simulator-start`, then read only selected ports as shown in `SKILL.md`.
2. `GET /v1/adapters/sim-healthy/functions` and `GET
   /v1/adapters/sim-healthy/functions/inspect`. Save the returned
   `catalog_revision`; a `sim-core` restart changes it.
3. Invoke `inspect` with an exact object such as
   `{"sequence":9007199254740993,"tiny":1e-10000}`. Core returns HTTP 200,
   retains `.arguments` and `.result` with exact numeric spelling, and
   `.status == "succeeded"`.
4. Invoke `fail`, `not-executed`, and `unknown`. Each returns HTTP 200 with its
   configured `status` and `reason_code`; these are explicit adapter replies,
   not transport-timeout evidence.
5. For `hold`, add a unique marker argument, start the POST asynchronously,
   poll `/v1/adapters/sim-healthy/function-invocations?function_key=hold` for
   the running item whose arguments contain that marker, and capture its exact
   `afi_...` ID. Then poll `GET /v1/sim/functions/invocations` until that ID is
   held, `POST /v1/sim/functions/invocations/{id}/release`, and confirm the
   original POST returns succeeded and
   `GET /v1/adapter-function-invocations/{id}` matches. Release returns 204 once
   for a held handler; confirm the pending list no longer contains that ID.
6. After a `sim-core` restart, the same function key returns a new catalog
   revision; a stale revision returns 409 `catalog_changed` before dispatch.

Every Core HTTP read is authoritative; the release 204 is not completion
evidence. Use a bounded poll (about 90 seconds) with two-second HTTP timeouts,
save each request/response, and finish with `mise run simulator-stop`. A generic
resubmit after a lost response can create a second invocation, so inspect Core
history first.

## Diagnose

Inspect logs with `mise daemons logs sim-core` or `mise daemons logs sim-web`.

- Startup refusal: inspect occupied ports and existing daemon ownership; never
  kill other sessions or purge a database to force startup. An existing
  `sqlite_path` needs startup without `--create`; `--create` requires an unused
  writable path.
- Core not ready: inspect `mise daemons logs sim-core`, configuration
  validation, SQLite path/schema, and schema version. The storage directory must
  exist for a fresh file. A `kind: simulator` Adapter also requires numeric
  loopback `http_addr`. A credential refusal such as
  `hearthd: check selected Agent key and adapter credentials` requires the
  selected provider's non-whitespace environment variable (default
  `HEARTH_OPENAI_API_KEY`) in the managed `sim-core` environment; check presence
  and nonemptiness without printing or capturing it. Core has no credential
  file fallback. Do not start a second Core or delete storage.
- Control unavailable: `/v1/sim/` returns 404 without a configured
  `kind: simulator` Adapter and 503 while Core is not ready, draining, or has
  too many outstanding control batches. Inspect `mise daemons logs sim-core`;
  controls have no separate listener to bind.
- Wrong/missing State: inspect units, support, dispositions, Adapter health, and
  availability. Simulator current values are not authoritative.
- Unexpected timeout: inspect typed parameter application, matching fresh
  evidence, ticker interference, and durable history before raising limits.
- Unchanging sequence: check pause state, availability, interval, and the
  single-value rule.
