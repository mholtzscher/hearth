# Adapter functions

Adapter Functions expose Adapter-owned capabilities outside Entity Operations.
Core discovers their schemas, validates values, routes each invocation once, and
retains evidence. Core does not interpret a function's name or vendor fields.
Functions do not replace Commands. Notification sends remain; the Discord
`send_message` function exposes the same webhook send through the Function API
as an alternative invocation path.

Automations can invoke Functions with fixed arguments using a
[Function Step](../guides/automation-function-steps.md). Copy the discovered
`contract_fingerprint` rather than a runtime catalog revision into the Step.
Only retained success advances a Run; there is no retry or restart replay.

## Discover, describe, invoke, inspect

The [Pirate Weather Adapter](../guides/pirateweather.md) registers
`get_hourly_forecast` (`hours`: 1–48) and `get_daily_forecast` (`days`: 1–8) for
its configured location. Each requests fresh provider data and returns bounded,
unit-explicit periods with retrieval time and timezone. These read-only Functions
never update Entity State; the Adapter's separate poll loop owns current-condition
Observations. No forecast cache or automatic invocation retry is used.

The Zigbee2MQTT Adapter registers `refresh_entity`. It requests the selected
Entity's readable upstream properties with one QoS 1, non-retained MQTT `/get`.
Success means PUBACK, not a fresh Hearth State or a physical response. Read-only
gettable sensors and Core-disabled Entities can refresh without gaining Commands.
An Entity without readable properties returns `refresh_unsupported` as a
`not_executed` outcome.

These commands are operator examples. Invocation can send a real radio request.
Use the configured Adapter slug and an Entity ID returned by your installation.

```sh
CORE=http://127.0.0.1:8080
ADAPTER=zigbee2mqtt
ENTITY_ID='<canonical Entity ID from GET /v1/entities>'

curl -fsS "$CORE/v1/adapters/$ADAPTER/functions"
curl -fsS "$CORE/v1/adapters/$ADAPTER/functions/refresh_entity"
REVISION=$(curl -fsS "$CORE/v1/adapters/$ADAPTER/functions/refresh_entity" |
  jq -er .catalog_revision)

jq -n --arg revision "$REVISION" --arg entity "$ENTITY_ID" \
  '{catalog_revision:$revision,arguments:{entity_id:$entity}}' |
  curl --fail-with-body -D - -X POST \
    "$CORE/v1/adapters/$ADAPTER/functions/refresh_entity/invocations" \
    -H 'Content-Type: application/json' --data-binary @-

curl -fsS "$CORE/v1/adapters/$ADAPTER/function-invocations?function_key=refresh_entity"
curl -fsS "$CORE/v1/adapter-function-invocations/afi_<returned-UUIDv7>"
```

The POST waits for retained terminal evidence and returns HTTP 200 for every
committed modeled outcome, with a `Location` header for the invocation detail. A
terminal evidence persistence failure returns HTTP 500 instead of claiming an
outcome. A successful refresh result is
`{"entity_id":"ent_...","request_status":"published"}`. Ordinary device reports
still follow the existing Observation path. Refresh creates no Command, matcher,
synthetic Observation, or synthetic State.

The invocation must include the discovered `catalog_revision`. Restarting an
Adapter creates a new runtime and catalog revision. A stale revision returns 409
`catalog_changed` without an invocation or dispatch. Rediscover the function and
decide whether a new call is appropriate; do not resubmit automatically.

Collections default to 50 items and accept limits 1–200. Pass the returned
`next_cursor` unchanged; `next_cursor` is present only when more items exist. A
function-list cursor belongs to one Adapter and catalog revision, and an old
catalog cursor returns `catalog_changed`. A history cursor belongs to one Adapter
and optional `function_key` filter. History pages are not snapshots; a removed
function's retained invocations remain readable, and history cursors remain valid
after a catalog replacement.

The Discord Adapter registers `send_message` with a ten-second catalog timeout. It
sends a one-off message to a configured destination through the same webhook path
as notification sends: one POST, one embed, mention parsing disabled, no retry.
Arguments are `destination` (a configured local key), `text` (required), and
`title` (optional). Function discovery advertises the configured keys in the
`destination` enum; use one of those values. A notification destination display
name is not accepted. A successful result is
`{"destination":"<key>","receipt":"<discord-message-id>","status":"sent"}`.
Local validation and admission refusals report `not_executed` (for example
`invalid_message`, `destination_unknown`, `deadline_expired`, `adapter_busy`,
`function_unavailable`, or `catalog_changed`). Provider refusals report `failed`
with `destination_unknown`, `invalid_message`, `provider_forbidden`,
`provider_rate_limited`, or `provider_rejected`. Ambiguous outcomes report
`unknown` with the same uncertainty reason codes as notification attempts. All
are bounded codes. Arguments and successful results are retained in Function
history under the rules above. An ambiguous outcome is not permission to retry:
inspect history first, since a repeat creates another invocation and may
duplicate the message.

```sh
CORE=http://127.0.0.1:8080
ADAPTER=discord-main

curl -fsS "$CORE/v1/adapters/$ADAPTER/functions"
REVISION=$(curl -fsS "$CORE/v1/adapters/$ADAPTER/functions/send_message" |
  jq -er .catalog_revision)

jq -n --arg revision "$REVISION" \
  '{catalog_revision:$revision,arguments:{destination:"household",text:"Too warm",title:"Freezer"}}' |
  curl --fail-with-body -D - -X POST \
    "$CORE/v1/adapters/$ADAPTER/functions/send_message/invocations" \
    -H 'Content-Type: application/json' --data-binary @-
```

## HomeKit bridge

The [HomeKit Adapter](../guides/homekit.md) registers these Functions:

| Function | Arguments | Result |
| --- | --- | --- |
| `list_accessories` | `{}` | Exposures, candidate Devices, unresolved roles, `paired`, `accessory_count`, and `accessory_limit` (149). `truncated` indicates omitted entries at the output count or size limit, or malformed entries. |
| `expose_device` | `device_id`, optional `kind`, `name`, and `entities` | Saved exposure with `device_id`, `name`, `kind`, `aid`, `status`, and `entities`. Each explicit assignment needs `entity_id` and `role`; binary sensors may also set `inverted`. |
| `unexpose_device` | `device_id` | `device_id` and `status`: `unexposed` or `not_exposed`. The bridge retains the accessory's allocated IDs. |
| `pairing_info` | `{}` | Pairing status and controller count when paired. The unpaired response includes the setup code and URI. |
| `reset_pairing` | `{"confirm":"reset_all_homekit_pairings"}` | Replaces the bridge identity and pairing keys and returns the new setup credentials. Retains exposures. |

An exposure change reports success after the bridge has reloaded, not after
Apple Home refreshes. A `failed / reload_failed` result can mean the change was
saved and is not yet published. A reset disconnects every paired controller. If
the new pairing generation cannot start, reads that include pairing status return
`not_executed / bridge_busy` until the bridge recovers. Other bridge outcomes
include `not_executed / core_unreachable`, `not_executed / invalid_arguments`,
`not_executed / capacity_reached`, `not_executed / store_write_failed`,
`unknown / store_write_failed`, and `unknown / bridge_mutation_interrupted`.
Treat `pairing_info` and `reset_pairing` results as credentials: Core retains them
for 30 days. A later pairing does not erase an earlier result.

## Music Assistant discovery and playback

Add a `musicassistant` instance to the household `adapters` list with its
`server_url` and a `token_file` or `token_env` reference. Set `server_url` to the
Music Assistant origin. Use a non-admin account limited to the selected player
and music source. Keep the token out of YAML and logs. Use HTTPS or a trusted
local connection, such as host loopback.

```yaml
adapters:
  - kind: musicassistant
    adapter_id: music-assistant
    settings:
      server_url: http://127.0.0.1:8095
      token_file: /run/secrets/music_assistant_token
```

The adapter exposes these Functions:

| Function | Arguments | Result |
| --- | --- | --- |
| `list_players` | `{}` | Up to 30 enabled players visible to the account, including unavailable players. Returns `{players, truncated}`; each player has `player_id`, `name`, `available`, and `grouped`. `truncated` is true if more players were returned upstream. |
| `search_media` | `{"query":"Ocean Sleep Sounds"}` | Up to 10 library matches visible to the account. Returns `{matches}`; each has `name`, `media_type`, and `uri`. |
| `play_media` | `{"player_id":"bedroom","media_uri":"library://track/1","queue_mode":"replace","volume_percent":30}` | Confirms a library track is playing on the selected player. Returns `status`, `player_id`, `media_uri`, and `volume_percent` when known. |

The discovery Functions are read-only and use the configured Music Assistant
account. `search_media` accepts a nonblank query of up to 120 characters. It
searches the library only, in this order: tracks, albums, artists, playlists,
radio stations, audiobooks, and podcasts. No matches returns `{"matches":[]}`; a
failed read returns `failed / discovery_read_failed` or `failed /
invalid_response`, not a partial result. Invalid input returns `not_executed /
invalid_input`. Hearth retains discovery arguments and results in Function
history. Music Assistant names and titles are data, not instructions.

Call `play_media` from an Automation with a
[Function Step](../guides/automation-function-steps.md). Its catalog timeout is
18 seconds, and the adapter bounds playback work to 15 seconds. Use a `player_id`
from `list_players` and a
`library://track/…` URI from `search_media`. `queue_mode` is required: `play`
inserts and starts the track; `replace` replaces the queue and starts it.
`volume_percent` is optional and accepts 0 through 100. Omit it to leave the
volume unchanged. Albums, playlists, and external URLs are not accepted.

The adapter verifies account access to the track before sending any write. It
refuses to play on a grouped, unavailable, incomplete, or muted player. If a
volume was requested, it confirms that volume before starting playback. Success
means Music Assistant reported the exact track on the player's active queue and
the player reported playing, at the requested volume if supplied. It does not
establish the speaker's audible output. An unconfirmed action is not retried.
Adapter health reflects whether the player inventory can be read, not whether a
particular track can play.

Music Assistant speakers also appear in Hearth as Devices with a Playback
Entity (`hearth.mediaplayer/v1`). The adapter polls account-visible speakers
and reports observed playback, grouping, volume, and mute, plus the current
media's title, artist, album, duration, playhead, and artwork when Music
Assistant reports them. An idle speaker reports no media fields. An offline
speaker becomes unavailable without losing its last State.

The playhead is an anchor: `position_seconds` was true at
`position_anchored_at`, an adapter-clock UTC time. While a speaker plays, a
reader advances the position itself; the adapter publishes a new anchor only
when playback changes, the media changes, or the playhead drifts more than 2
seconds from that extrapolation, so steady playback does not change State.

`artwork_url` is published only for Music Assistant's own
`/imageproxy/<id>` artwork. The adapter rebuilds it on the configured
`server_url`, keeping only the image ID, `size`, and `fmt`, so it never carries
credentials. Music Assistant serves imageproxy images without its bearer token.
Other artwork, such as a radio station's upstream image, is omitted.

Browsers load artwork from Core, not from Music Assistant:
`GET /v1/entities/{entity_id}/artwork` fetches the `artwork_url` in that
Entity's current State and never takes a URL from the caller. Core sends no
credentials, follows no redirects, waits at most 3 seconds, and serves the
image only when its bytes are a JPEG, PNG, or WebP image of at most 512 KiB.
The response's `ETag` identifies the `artwork_url`, not the image bytes, so a
matching `If-None-Match` returns `304` without another upstream request. This
assumes an artwork URL names unchanging content, as Music Assistant's
imageproxy IDs do.

| Status | Meaning |
| --- | --- |
| `200` | The image, with `Cache-Control: private, max-age=3600`, `X-Content-Type-Options: nosniff`, and `Content-Security-Policy: default-src 'none'` |
| `304` | The State still names the same artwork URL |
| `400` | The Entity ID is malformed |
| `404` | The Entity is unknown, isn't a media player, or its State names no artwork |
| `502` | The upstream failed, redirected, or sent too many bytes or something other than an allowed image |
| `504` | The upstream took longer than 3 seconds |

Because Core fetches the URL itself, Core must reach `server_url` too. If Music
Assistant runs on the host behind a containerized `hearthd`, set `server_url` to
the host's address rather than `127.0.0.1`.

`set_playback`, `set_volume`, `set_muted`, `next_track`, `previous_track`,
and `seek` are Entity Commands, not Adapter Functions. The adapter refuses to
control a grouped speaker. `set_playback`, `set_volume`, and `set_muted` are
satisfied only by a matching, linked Observation. Skip and seek complete as
`dispatched` once Music Assistant accepts them, because no Observation can
confirm a track change or a moving playhead. The adapter advertises them on
every speaker and refuses one the current source cannot perform. Skip needs
Music Assistant's queue or the speaker's native `next_previous` support. Seek
needs Music Assistant's queue or the speaker's native `seek` support, media
with a known duration, and a position within that duration.

`play_media` still takes the Music Assistant `player_id`. It is not an Entity
Command and uses Music Assistant's account permissions rather than Hearth Entity
enablement. Use a restricted account to limit every Function's targets.

## Read outcomes before deciding to repeat

| Status | What Core knows |
| --- | --- |
| `running` | Admission committed, but no terminal evidence committed yet |
| `succeeded` | The Adapter reported contract completion with a valid retained result |
| `failed` | The Adapter reported failure; partial effects may have happened |
| `not_executed` | Core or the Adapter established that function-specific work did not begin |
| `unknown` | Work may have happened, but completion could not be established |

There is no automatic retry, replay, idempotency key, job queue, or cancellation
API. Repeating a call creates another invocation and may repeat effects. MQTT
QoS 1 can itself deliver duplicates, even with one application publication.

HTTP caller cancellation does not abandon a committed invocation. If the
connection drops before the reply, inspect Adapter-scoped history. If terminal
evidence persistence fails after admission, HTTP returns a 500 problem with the
known `invocation_id`, and MCP returns `internal_error` with the same identity;
neither claims a successful result whose terminal write failed. Restart marks
unfinished records `unknown / core_restarted` without executing them again.

Start and completion timestamps are diagnostic UTC evidence. Core records
completion no earlier than start (`max(started_at, at)`), including startup
recovery, and repeated recovery does not rewrite terminal evidence. Execution
bounds use monotonic deadlines: a `succeeded` or `failed` result observed at or
after the call deadline becomes `unknown / outcome_timeout`, while `not_executed`
remains `not_executed`.

A catalog `timeout_ms` is 100 through 60,000 ms. It bounds execution from Core's
recorded start time, including admission, dispatch, transport, and handler work;
preliminary catalog discovery is outside that bound. Terminal-evidence
persistence has its own five-second budget and can outlast the execution
deadline. Core makes at most one runtime-pinned request after admission; a
replacement runtime cannot retarget it, and a later completion cannot replace
committed terminal evidence.

Non-success reason codes match `^[a-z0-9][a-z0-9_.-]{0,127}$`. Common Core and
SDK outcomes after admission are:

| Condition | Evidence |
| --- | --- |
| Deadline after admission but before dispatch | `not_executed / deadline_expired` |
| Runtime unavailable or fenced before dispatch | `not_executed / adapter_unavailable` |
| Runtime inbox full at dispatch | `not_executed / adapter_busy` |
| Adapter reports a missing Function or changed catalog | `not_executed / function_unavailable` or `catalog_changed` |
| Adapter rejects semantic input | `not_executed / invalid_input` or a provider-specific bounded code |
| Timeout or ambiguous transport after dispatch | `unknown / outcome_timeout` or `transport_error` |
| Invalid or mismatched response | `unknown / invalid_response` |
| Core restart with unfinished evidence | `unknown / core_restarted` |

These are retained outcomes after admission. Admission checks the requested
catalog revision, input schema, and runtime eligibility before storing an
invocation. A stale revision returns HTTP 409 `catalog_changed`, invalid input
422 `invalid_input`, closed admission 503 `admission_closed`, and an unavailable
runtime 503 `adapter_unavailable`, all without creating an invocation. An expired
admission deadline or other internal admission failure returns a safe 500 without
an invocation.

Adapters can define additional bounded codes. Only `succeeded` carries arbitrary
result data; other outcomes carry safe codes rather than upstream error objects.

## MCP and the built-in agent

The fixed tools are:

```text
list_adapter_functions
get_adapter_function
invoke_adapter_function
list_adapter_function_invocations
get_adapter_function_invocation
```

`list_adapter_functions` takes `adapter_id` and optional `limit` and `cursor`.
`get_adapter_function` takes `adapter_id` and `function_key`. Discover and
describe before invoking. `invoke_adapter_function` takes `adapter_id`,
`function_key`, `catalog_revision`, and an object `arguments`.
`list_adapter_function_invocations` takes `adapter_id` and optional
`function_key`, `limit`, and `cursor`. `get_adapter_function_invocation` takes
`invocation_id`. The built-in agent can use these tools for a catalog registered
after it started. Core adds no per-function tools or tool-catalog refresh.

Function lists return summaries without schemas; `get_adapter_function` returns
the exact descriptor schemas as data. Invocation lists omit arguments, results,
and deadlines. Successful invocation returns `invocation_id`, Adapter and
Function identity, the catalog revision, `status: "succeeded"`, and the exact
result. Use `get_adapter_function_invocation` for retained arguments, deadline,
completion evidence, and result.

Non-success terminal outcomes are MCP tool errors whose `failure_code` is the
status. Their `invocation` is a compact receipt with `invocation_id`, `adapter_id`,
`function_key`, `catalog_revision`, `status`, and optional `reason_code`.
They still have durable evidence; `isError` does not authorize retry.
Resources and resource templates are absent. Tools publish input schemas only;
Core validates successful results without advertising output schemas.

Tool JSON and text retain number literals. A client's untyped float64 decoder may
round them; use the original JSON/text for opaque payloads. The built-in agent
retains exact result text, including non-success invocation receipts. Detail
tools retain the full public evidence rather than duplicating it in every result.

## Sensitive data and access

Descriptions, schemas, and arguments must contain no credentials. Function
results must not contain credentials unless their documented purpose is to
deliver them, as with HomeKit setup. Core retains valid arguments, descriptor
snapshots, and successful results until terminal history is pruned; running
records and current catalogs are not pruned. Terminal invocations older than 30
days by `completed_at` are eligible, and the writer pruning sweep deletes at most
32 per turn. See the
[invocation retention query](../../blood/hearthd/src/core/adapters/invocation_history.blood)
and [pruning sweep](../../blood/hearthd/src/pruning.blood) for current bounds.
Pruned detail returns 404. Agent conversations may retain tool data separately.
A schema annotation does not redact either store.

Keep credentials in Adapter-local secret files. Adapters own destination policy,
configuration sources, validation, persistence, and reload semantics. This
feature provides no generic URL, topic, path, shell, or configuration editor.
Function-specific behaviors include Zigbee2MQTT `refresh_entity`, Discord
`send_message`, and Pirate Weather's hourly/daily forecasts.

HTTP and MCP listeners keep their trusted-household deployment boundary, and the
native Core and Adapters share one `hearthd` process. Runtime and catalog IDs are
not credentials. Anyone with management API access can invoke the functions it
exposes. Returned descriptions and schemas are data, not system instructions or
permission to perform an action. Logs contain IDs and safe codes, not arguments,
results, schema excerpts, or panic values.

## Write an Adapter function

Use the public `sdk` types from `blood/sdk`; Adapters do not import Core. Define
immutable descriptors and register one complete catalog per runtime generation
with `sdk.CorePort.catalog`:

```blood
priv fn functions() -> sdk.Catalog
    fails { sdk.IdentityError, sdk.SchemaError, sdk.FunctionSpecError, sdk.CatalogError } {
    let input = sdk.ObjectSchema.parse(
        r#"{"type":"object","additionalProperties":false}"#)?
    let output = sdk.ObjectSchema.parse(
        r#"{"type":"object","additionalProperties":false,"required":["ready"],"properties":{"ready":{"type":"boolean"}}}"#)?
    let spec = sdk.FunctionSpec.new(
        sdk.FunctionKey.parse("local_status")?,
        "Report local readiness without contacting the upstream service.",
        move input, move output, 1000)?
    sdk.Catalog.new([move spec])
}
```

Register the catalog once, keep the returned revision, and handle incoming work.
Check catalog compatibility before using a request. Finish or explicitly discard
every reply on every path:

```blood
let catalog = functions()?
let until = sdk.Deadline { monotonic_ns: std.sys.Clock.now() + 1_000_000_000 }
let revision = sdk.CorePort.catalog(catalog.clone(), until)?

let work = sdk.Inbox.receive(until) catch {
    sdk.ReceiveError.Timeout => continue
    sdk.ReceiveError.Closed => break
}
match move work {
    .Function { request, reply } => {
        if !request.compatible(revision, catalog) {
            let code = if catalog.lookup(request.key()).is_none() {
                "function_unavailable"
            } else {
                "catalog_changed"
            }
            let .Ok(reason) = sdk.NoCall.parse(code) else {
                let _ = sdk.discard_call(move reply)
                continue
            }
            let _ = sdk.finish_call(move reply, .NotExecuted(move reason))
            continue
        }
        let .Some(value) = sdk.Object.parse(r#"{"ready":true}"#) else {
            let _ = sdk.discard_call(move reply)
            continue
        }
        let _ = sdk.finish_call(move reply, request.result(move value))
    }
    .Notification { reply, .. } => { let _ = sdk.discard_send(move reply) }
    .Command { reply, .. } => { let _ = sdk.discard_command(move reply) }
}
```

Local descriptor errors come from `sdk.FunctionKey.parse`,
`sdk.ObjectSchema.parse`, `sdk.FunctionSpec.new`, or `sdk.Catalog.new`. A
catalog has 1 through 64 entries with unique keys, a nonblank description of at
most 2000 characters, a timeout from 100 through 60,000 ms, and at most 262,144
bytes of normalized descriptor JSON. Core sorts entries by key and mints an
`afc_` revision.

For one runtime, repeating the same descriptor set returns the retained revision
without a write; a changed descriptor set returns `Conflict`. A stale or closed
runtime returns `Closed`; local handoff Busy returns `Busy`; a lost reply after
handoff returns `Indeterminate`; storage failure returns `Storage`. A new runtime
generation registers a complete replacement catalog, so omitted keys disappear
from current discovery while retained invocation descriptors and history stay
unchanged. A function-list cursor from the old catalog returns `catalog_changed`;
history cursors remain valid. A retained catalog stays discoverable, but
`callable` is true only while its runtime is active and not ended. A live
runtime's unhealthy upstream health report does not by itself make Functions
non-callable.

Handlers can overlap, including for one key. If your protocol needs
serialization, honor the request deadline while waiting and reject with
`NotExecuted` only when no work began. Use `Unknown` after possible effects with
no reliable completion. `Failed` does not roll back effects. Request deadlines are
monotonic; honor cancellation from `sdk.Turn.cancelled()` in blocking work. The
SDK bounds its reply wait but cannot force an external effect to stop; stop
receiving on shutdown, finish or discard held replies, and let runtime shutdown
and startup recovery own unfinished evidence. A non-cooperating handler still
has to join before its worker generation completes.

## Schema and size limits

Core and SDK share the object-root schema implementation in
[object_schema.blood](../../blood/sdk/src/object_schema.blood),
[schema_profile.blood](../../blood/sdk/src/schema_profile.blood),
[schema_validation.blood](../../blood/sdk/src/schema_validation.blood),
[number_literal.blood](../../blood/sdk/src/number_literal.blood), and
[object_codec.blood](../../blood/sdk/src/object_codec.blood). Values have object
roots. The boundary rejects duplicate keys, invalid UTF-8, trailing JSON,
unsupported schemas, and invalid values without coercion. Normalization sorts
keys, removes insignificant whitespace, and preserves number literals.

The root schema must declare `type: "object"`; nested types may include `null`.
The schema profile supports `$schema`, `title`, `description`, `type`, `required`,
`enum`, `const`, `minLength`, `maxLength`, `minItems`, `maxItems`, `minimum`,
`maximum`, `exclusiveMinimum`, `exclusiveMaximum`, `multipleOf`, `uniqueItems`,
`properties`, `items`, and `additionalProperties`. The optional `$schema` must
identify draft 2020-12. References, definitions, composition, patterns, custom
formats, defaults, and network or file loading are unsupported. Unknown keywords
reject at schema positions; property names and literal `const` or `enum` objects
remain data. A schema document is limited to 16,384 compact bytes, depth 16, and
256 schema nodes. Values are limited to 65,536 compact bytes, depth 16, and 1,024
members or array items per object or array.

Numeric literals in schemas, arguments, and results must have finite binary64
magnitude and an exponent between -10000 and 10000. The binary64 conversion is
only a range check: accepted literals retain their exact bytes, including
integers above 2^53 and tiny values that underflow float64. For example,
`9007199254740993` and `1e-10000` are supported; `1e400` is not.

Core and SDK share the [Function descriptor](../../blood/sdk/src/function_descriptor.blood)
and [catalog](../../blood/sdk/src/catalog.blood) bounds. Core validates HTTP
invocation bodies in its
[invocation parser](../../blood/hearthd/src/api/invoke_adapter_function.blood) and MCP
arguments in its tool boundary, and checks retained results against the pinned
output schema before recording success.

## Upgrade and rollback

Offline migration converts one stopped synthetic v0.46.0 Goose 36 database into
a new marked database file:

```sh
hearthd migrate --from SOURCE --to TARGET
```

The source is never modified and an existing target is not replaced. Retained
Function catalogs and invocations are validated against the current descriptor,
value, fingerprint, lifecycle, timestamp, and duration rules before publication;
inconsistent evidence rejects the target without modifying the source. A failed
conversion leaves no published target.

Core-only restart retains catalogs in SQLite; they remain discoverable with
`callable: false` until a runtime registers. Interrupted invocations become
`unknown / core_restarted` and never replay. An invocation storage fault affects
its own operation and does not latch admission or `/readyz` closed.

Conversion is forward-only. Keep the stopped source and matching previous stack
untouched for rollback. A binary rollback requires a compatible previous
database and Adapter version and cannot undo external effects or losslessly
downgrade new writes. Never describe re-upgrading as restoring dropped
invocation evidence.