# Scripted simulator

One `hearthd` process runs configured `kind: simulator` Adapters in-process
through the shared Blood SDK. Core owns canonical identities, validation, State,
Commands, notifications, Functions, and execution history. The simulator supplies
scripted inputs and configured outcomes. It does not model physical Devices or
prove external delivery. No broker is required or configured.

## Configuration

The [minimal example](../../configs/simulator.example.yaml) declares one
`simulator` Adapter with one `hearth.power/v1` light Entity. The
[validation inventory](../../configs/scripted.simulator.yaml) is the default for
`mise run simulator-start` and defines the five scripted profiles. Each is a
household configuration file for one `hearthd` process.

### Managed stack

From the repository root, `mise run simulator-start` creates
`.data/simulator-stack/storage`, installs dashboard dependencies when absent,
builds the Blood release binary, and starts the `simulator-stack` daemon group.
The group has two daemons on Mise-assigned loopback ports:

- `sim-core` runs [scripts/simulator-start](../../scripts/simulator-start). The
  script requires numeric `SIM_CORE_PORT` from 1 to 65535, execs the release
  binary `.data/blood-hearthd/bin/hearthd` with
  `--config configs/scripted.simulator.yaml`,
  `--http-addr 127.0.0.1:$SIM_CORE_PORT`, and
  `--sqlite-path .data/simulator-stack/storage/hearthd.db`, and adds
  `--create` only when that database file does not exist. The script refuses a
  symlink or non-regular path at the database location. When
  `.data/clickstack/otlp-headers` exists, it also requires numeric
  `SIM_CLICKSTACK_PORT` and wires loopback OTLP endpoint and headers; otherwise
  it clears exporter endpoint and header variables.
- `sim-web` depends on `sim-core`. It serves the dashboard on
  `127.0.0.1:$SIM_WEB_PORT` and proxies Core through
  `HEARTHD_URL=http://127.0.0.1:$SIM_CORE_PORT`.

Read only selected ports from `mise env --json`, such as `SIM_CORE_PORT` and
`SIM_WEB_PORT`. Do not print the full environment because it can contain
credentials. `mise run simulator-stop` stops `sim-web` and `sim-core` and
preserves storage.

Simulator storage is worktree-local private data under
`.data/simulator-stack/storage/hearthd.db`. The path is gitignored and is not a
household database. Restarting reuses the existing file; use a fresh worktree or
path for an isolated run, and do not point simulator storage at household data.

The checked-in scripted configurations use the default OpenAI provider with
`agent.base_url: https://127.0.0.1:1` and
`agent.starter_questions.enabled: false`. The loopback base URL serves no model
requests and starter questions are disabled. Core still validates the default
provider credential while loading configuration, so set a non-whitespace
`HEARTH_OPENAI_API_KEY` before starting `sim-core`. A synthetic value such as
`synthetic-only` is sufficient for simulator validation. Selecting another
provider requires that provider's own non-whitespace environment credential.
Keep real credentials out of YAML, command arguments, logs, and captures.

### Top-level fields

CLI flags override `HEARTHD_*` environment variables, which override YAML,
which overrides built-in defaults. Top-level fields are `http_addr`,
`sqlite_path`, `household_timezone`, `household_unit_system`,
`observation_retention`, `automation_history_retention`, `agent`, and
`adapters`. Unknown fields are rejected. There is no broker URL or `control_addr`
setting; simulator controls use the Core HTTP listener.

If any `kind: simulator` Adapter is configured, the effective `http_addr` must
be numeric loopback: `127.x.x.x:port` or `[::1]:port`. Hostnames such as
`localhost`, wildcard listeners such as `:8080` or `0.0.0.0:8080`, and
non-loopback addresses are rejected before startup. The default listener is
`127.0.0.1:8080`. `sqlite_path` and `household_timezone` are required.
`--create` initializes a new SQLite database at an unused path; a restart opens
the existing path without `--create`.

### Adapters and settings

Each `adapters` entry declares `kind`, `adapter_id`, and `settings`.
`adapter_id` is a lowercase key of at most 63 characters from letters, digits,
`_`, and `-`, starting with a letter or digit, and is unique across the file.
A simulator Adapter uses `kind: simulator`. Each `settings` mapping accepts only
`devices`, `notifications`, and `functions`.

`settings: {}` selects the built-in two-Device profile: `simulated-light` with
a `hearth.power/v1` `power` Entity, and `simulated-garage-door` with a
`hearth.cover/v1` `door` Entity. The built-in cover `set` sets the requested
position with idle motion and publishes a linked Observation; `stop` accepts
without publishing. Any non-empty `settings` mapping needs at least one of
`devices`, `notifications`, or `functions`. An explicit `devices: []` is
accepted only when `notifications` or `functions` provides entries. Device
binding keys are unique within an Adapter and can repeat across Adapters. Each
Adapter has its own native worker thread, health, capture window, and Function
catalog.

### Scripted profiles

`configs/scripted.simulator.yaml` runs five independent Adapters in the one
`hearthd` process:

| Adapter ID | Script and fixture behavior |
| --- | --- |
| `sim-healthy` | Covers 21 of the 25 built-in Entity types supported by the SDK (113 Entities), omitting `hearth.colorrgb/v1`, `hearth.lock/v1`, `hearth.mediaplayer/v1`, and `hearth.textsensor/v1`, and declares the fixture destinations `accepted`, `rejected`, `not-sent`, `unknown`, and `held`, plus Functions `inspect`, `fail`, `not-executed`, `unknown`, and `hold` |
| `sim-unhealthy` | One Device at `unhealthy:hearth.external_system_unavailable` with `omit_availability_when_unhealthy: true`, `source_time_offset: -24h`, and `received_time_offset: +2m` |
| `sim-rejecting` | Plug and light whose Commands reject with Core failure `upstream_rejected` |
| `sim-timeout` | Plug and light whose Commands use `accept-no-publish` so observed Commands finish `outcome_timeout` |
| `sim-unavailable` | Light with unavailable Entities and reason `adapter.simulated-unavailable-light.measurement_stale`; its `power` `set` accepts, applies parameters, and uses `mark_available: true` |

Discover Entity IDs from `GET /v1/sim/entities` by `adapter_id`,
`binding_key`, and `key`. Do not reuse IDs across databases.

### Devices and Entities

Each Device declares `binding_key`, `name`, `kind`, optional `health`,
optional `omit_availability_when_unhealthy`, and `entities`. The
[Device and Entity parsers](../../blood/hearthd/src/simulator/device_plan.blood)
validate these declarations before registration. `binding_key` is
unique within its Adapter and can repeat across Adapters. Supported kinds are
`light`, `relay`, `sensor`, `air-purifier`, `lock`, `cover`, and `thermostat`.
A Device has 1 to 64 Entities with unique local `key` values. Entity `type`,
`support`, configured values, and outputs are validated when configuration
loads; Core still enforces the complete Entity contract during registration and
report processing.

Each Entity declares `key`, `name`, `type`, and `support`. A State Entity also
declares `initial`. An event source has no `initial` and advertises event names
in its support.

| Field | Behavior |
| --- | --- |
| `initial` | Required schema-valid value for every non-event Entity, even with an output script; forbidden for event sources |
| `outputs.values` | The first value publishes at startup when available; a multi-value list then loops through subsequent values |
| `outputs.interval` | Positive duration string such as `5s`; required for multi-value lists, while one value publishes once |
| `available`, `availability_reason` | Default to available. `available: false` requires a valid `adapter.*` or `hearth.external_system_unavailable` reason code, suppresses startup publication, and keeps the output schedule disarmed |
| `source_time_offset`, `received_time_offset` | Signed durations such as `-24h` or `+2m` that shift Observation source and adapter acquisition timestamps. Core records its own receipt time |
| `commands` | Per-operation response rules; omitted operations default to `accept-and-publish` with parameter application enabled |

State Entities publish Observations. Event sources publish configured event names
and never have canonical State. Without output values, an available State Entity
publishes `initial` once and an event source stays silent. With output values,
the first value publishes at startup when the Entity is available and the list
advances on each interval. A paused Entity stops scheduled advancement and
resumes from its current list position with the next interval scheduled from
resume time.

Device `health` defaults to `healthy` and accepts `unhealthy:` with a valid
`adapter.*` or `hearth.external_system_unavailable` reason, for example
`unhealthy:hearth.external_system_unavailable`. The first unhealthy Device makes
its Adapter unhealthy without changing other Adapters. Unhealthy Devices reject
Commands before acceptance. `omit_availability_when_unhealthy: true` skips that
Device's startup availability report and requires unhealthy health.

`hearth.enumaction/v1` is a stateless action Entity. It takes `initial: {}` and
advertises trigger names in support. Core retains a dispatched Command and keeps
State null; a simulator action report is recorded as rejected
`invalid_value` in State history rather than applied. Use `accept-no-publish`
for action triggers to avoid the placeholder Observation.

### Commands

Each operation under `commands` must be declared in the Entity support. The
[command rule parser](../../blood/hearthd/src/simulator/command_rule.blood) and
[parameter application](../../blood/hearthd/src/simulator/apply_command.blood)
own the accepted fields and typed setters. Rules accept:

- `behavior: accept-and-publish` (default): accept and publish a linked
  Observation of the resulting State when a current State exists. Observed
  Commands become satisfied only when that matching linked evidence is recorded.
- `behavior: accept-no-publish`: accept without an outcome Observation.
  Observed Commands reach `outcome_timeout`; dispatch-only operations such as
  action triggers and cover stop complete on acceptance.
- `behavior: reject`: reject with Core failure `upstream_rejected`. Optional
  `reason` defaults to `simulated rejection`. Reject is invalid with
  `mark_available`.
- `apply_parameters`: defaults to true for accepted publishing Commands. It
  updates an existing State only for typed setters: power `set`; light
  brightness and temperature, with temperature preserving `active`; thermostat
  `set_target`, `set_range`, `set_mode`, `set_fan_mode`, and
  `set_humidity`; and setting numeric value, enumeration, and lock setters.
  Temperatures are integer milli-Celsius. Color coordinates, media controls,
  cover position and stop, choices, and triggers leave the scripted State
  unchanged. A missing current State produces no Observation; an incompatible
  existing State stays unchanged.
- `mark_available: true`: report availability before an accepted Command,
  restoring an unavailable Entity and arming its output schedule. It is invalid
  with reject behavior and cannot repair an unhealthy Adapter.

Pausing an Entity stops scheduled script advancement, not Commands or explicit
control publishes. Explicit publish does not move the script index or change
pause or availability state.

### Notifications

Each entry under an Adapter's `notifications` declares `key`, `name`, optional
`outcome`, optional `reason_code`, and optional `hold`. Keys are unique per
Adapter and an Adapter has at most 64 destinations. `outcome` defaults to
`accepted`, `hold` defaults to false, and the other outcomes are `rejected`,
`not_sent`, and `unknown`.
Outcome and reason combinations follow the
[notification evidence rules](notifications.md):

| Outcome | Allowed `reason_code` |
| --- | --- |
| `accepted` | None |
| `rejected` | `destination_unknown`, `invalid_message`, `provider_forbidden`, `provider_rate_limited`, `provider_rejected` |
| `not_sent` | `destination_unavailable`, `adapter_busy`, `deadline_expired` |
| `unknown` | `outcome_timeout`, `invalid_response`, `transport_error`, `core_restarted`, `provider_error` |

The Adapter registers its configured keys with Core, which assigns stable
`ndst_` destination identities. A held request snapshots its behavior at
admission. Behavior updates through control affect future requests only.
Release answers the admitted request once and never resends or redispatches it.
Held requests also settle at their deadline or on simulator shutdown.

Captures live in memory per Adapter, reset on restart, and retain at most 1000
finished or pending entries as implemented in
[`notification_captures.blood`](../../blood/hearthd/src/simulator/notification_captures.blood).
A full capture window evicts a finished entry first. If all 1000 entries are pending, new work returns
`not_sent/adapter_busy` without a capture and advances dropped metadata.
Pagination and truncation metadata matter when asserting absence or receive
counts. Core's retained Attempt is the outcome authority. Follow the
[HTTP control guide](../../.agents/skills/simulator-validation/references/http-control.md#native-notification-controls)
for capture fields and exact-ID verification.

### Functions

Each entry under an Adapter's `functions` declares:

- A unique `key`, a nonblank `description` of at most 2000 Unicode scalars,
  and required `input_schema` and `output_schema` using the
  [bounded Function schema profile](adapter-functions.md#schema-and-size-limits).
  An Adapter has at most 64 Functions.
- `timeout_ms`: handler deadline from 100 to 60000 milliseconds. Omitted or
  zero selects 1000 milliseconds.
- `outcome`: defaults to `succeeded`; alternatives are `failed`,
  `not_executed`, and `unknown`. Each non-success outcome requires a valid
  `reason_code` and must not set `echo_arguments: true` or supply `result`.
- For success, `reason_code` must be absent or empty. Use either `result`
  (defaults to `{}`) validated against `output_schema`, or `echo_arguments: true`
  to echo the checked invocation arguments as the result. Echoed arguments must
  also match the output schema; otherwise the SDK returns
  `unknown/invalid_response`.
- `hold: true`: wait for control release, deadline, or simulator shutdown.

Each Adapter registers an immutable Function catalog with Core and a catalog
revision. Independent held invocations can overlap. The simulator keeps up to
1000 captures per Adapter, evicting the oldest non-held capture first and
returning `not_executed/adapter_busy` when all captures are held, as implemented
in [`function_captures.blood`](../../blood/hearthd/src/simulator/function_captures.blood)
and [`functions.blood`](../../blood/hearthd/src/simulator/functions.blood). Release
lets a held handler return its configured outcome, after which the SDK still
validates the result and deadline. A deadline yields `unknown/outcome_timeout`, and
shutdown yields `unknown/adapter_stopping`. Configured failures are explicit
replies, not simulated transport faults. The
[Function contract](adapter-functions.md) owns discovery, invocation, and
retained evidence.

## Loopback controls

When at least one `kind: simulator` Adapter is configured, Core serves controls
at `/v1/sim/` on the same `http_addr` as its public API, for example
`http://127.0.0.1:$SIM_CORE_PORT/v1/sim/entities`. There is no separate control
port. Without a configured simulator Adapter these paths return 404. Controls
are unauthenticated, and the numeric-loopback listener requirement keeps them
local. Requests return 503 while Core is not ready or draining, while 16 control
batches are outstanding, or when an unscoped request targets more than 32
simulator Adapters.

The [HTTP control guide](../../.agents/skills/simulator-validation/references/http-control.md)
lists payloads, pagination rules, and exact-ID verification examples. The
control routes are:

| Method and path | Effect |
| --- | --- |
| `GET /v1/sim/entities` | JSON array of scripted Entity snapshots |
| `POST /v1/sim/entities/{entity_id}/pause` | Pause scheduled output; returns the snapshot with `paused: true` |
| `POST /v1/sim/entities/{entity_id}/resume` | Resume scheduled output from the script position with the next interval; returns `paused: false` |
| `POST /v1/sim/entities/{entity_id}/publish` | Publish State with `{"value": ...}` or omit `value` to republish current scripted State; event sources require `{"name": "..."}` |
| `GET /v1/sim/notifications/destinations` | Configured destinations with `adapter_id`, `key`, Core `destination_id`, and current behavior |
| `PUT /v1/sim/notifications/destinations/{destination_id}/behavior` | Replace behavior for future requests with required `outcome` and `hold` and optional `reason_code` |
| `GET /v1/sim/notifications/requests` | Capture page with `items`, per-Adapter `metadata`, and `has_more`. `after_sequence` is exclusive and requires `adapter_id`; `limit` is 1 to 1000, default 100 |
| `POST /v1/sim/notifications/requests/{attempt_id}/release` | Return 204 while the Attempt ID remains retained, idempotently for finished captures; 404 for unknown, evicted, or post-restart IDs |
| `GET /v1/sim/functions/invocations` | Array of `{adapter_id, invocation_id}` for held Function invocations |
| `POST /v1/sim/functions/invocations/{invocation_id}/release` | Return 204 once for a held invocation; 404 for unknown, already completed, or post-restart IDs |

Snapshots include `adapter_id`, `binding_key`, `key`, `entity_id`,
`entity_type`, `event_source`, `paused`, and `current`. They are simulator
state, not Core State. An event snapshot may show its last event name while Core
has `state: null`. Binding keys can repeat across Adapters, so discover by
`adapter_id`, `binding_key`, and `key`.

A successful publish returns the snapshot plus exactly one canonical
`observation_id` or `event_id`. It proves the report was submitted and Core
assigned an ID; it does not by itself prove applied State or an external effect.
For example, an action placeholder returns an `observation_id` whose Core
history disposition is `rejected/invalid_value`. Save the returned ID and look
up that exact publication and disposition through Core history. Do not blindly retry a
mutation after an ambiguous transport failure.

There is no simulator send endpoint. Manual notifications use Core's destination
send API, and Function discovery and invocation use Core's public Adapter
Function routes. Notification release returns 204 without proving terminal
Core outcome, and Function release returns 204 without proving terminal
invocation outcome. Read Core's exact Attempt or Invocation ID for retained
evidence.
