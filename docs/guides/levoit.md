# Levoit air purifier Adapter

`hearthd`'s Levoit Adapter discovers every supported Core 400S and Core 600S on
one US VeSync account. It runs in the same process as Core through the shared
SDK, using the household `adapters` configuration, without Home Assistant, a
separate database, or an inbound server.

This Adapter uses an unofficial cloud protocol. It needs outbound HTTPS to
`smartapi.vesync.com`. Internet or VeSync outages interrupt readings and
control. Other models, regions, MFA, and Apple/Google-only login are unsupported.
Do not disable account protection to use the Adapter.

## Configure and run

1. Pair your purifiers in VeSync and verify ordinary email/password login works.
2. Create a private regular JSON file containing `email` and `password` string
   fields. Give the `hearthd` process user read access and remove group and other
   permissions, for example mode `0600`. The file is read at startup, limited to
   16 KiB, and must not be a symlink or URL. Never put the values in YAML,
   command arguments, logs, or source control.
3. Copy the [example configuration](../../configs/levoit.example.yaml) to a
   private file. Under `adapters`, set a stable unique `adapter_id`, set
   `credentials_file` to the private JSON path, and set the household
   `sqlite_path` and `http_addr`. The example also selects an Agent provider,
   which requires its credential in the process environment before launch.
4. From the checkout root, build and start `hearthd` with the configuration.
   Pass `--create` only for a fresh `sqlite_path`; if `sqlite_path` already
   exists, omit `--create`.

```sh
mise run blood-build
.data/blood-hearthd/bin/hearthd --config /path/to/levoit.yaml --create
```

Adapter settings come only from the household YAML `adapters`
entry; there are no Levoit-specific flags or environment overrides. Restart
`hearthd` after changing configuration or credentials. Session tokens remain in
memory and are never written to disk.

| Setting | Meaning |
| --- | --- |
| `adapter_id` | Stable subject-safe Adapter instance slug |
| `credentials_file` | Required private regular JSON file, at most 16 KiB |
| `poll_interval` | Default `60s`, range `30s`–`1h` |
| `time_zone` | IANA timezone sent as protocol metadata; default `UTC` |

An omitted or empty `time_zone` uses `UTC`; other values must be valid IANA
timezones. The Adapter sends credentials only to `smartapi.vesync.com`.

## Read and control the purifiers

Each purifier is one Device of kind `air-purifier`, containing these Entities:

| Entity key | Name | Value | Control |
| --- | --- | --- | --- |
| `power` | Power | Boolean enabled flag | Boolean `set` |
| `mode` | Mode | `manual`, `auto`, `sleep` | String `set` |
| `fan-level` | Manual fan level | Stored manual selection `1`–`4`, as a string | String `set` |
| `display` | Display | Configured screen enabled flag | Boolean `set` |
| `child-lock` | Child lock | Boolean child lock | Boolean `set` |
| `pm25` | PM2.5 | PM2.5 concentration, `µg/m³`, with EPA's PM2.5 scale (`epa_pm25_2024`) | Read-only |
| `filter-life` | Filter life | Remaining filter life, percent | Read-only |

Use the existing Entity APIs, MCP tools, history, and automations. For example,
`power.set` takes `{"value":true}` and `fan-level.set` takes `{"value":"3"}`.
There are no Adapter Functions. Dashboards show and control a purifier with the
AirPurifier card or tile; see [dashboards](../reference/dashboards.md).

Setting a fan level selects manual mode. Selecting `manual` explicitly starts
at level 1. Mode and fan-level Commands optimistically report power on as well.
`fan-level` is the stored manual selection, not measured fan speed in
auto/sleep mode. If the provider does not report that selection, the Entity
becomes unavailable instead of inventing a value. `display` reports the
configured setting, not whether the screen is temporarily illuminated.
Negative or out-of-range measurements make only that measurement unavailable;
valid siblings still update.

### Optimistic control

A Command sends one mutation. After VeSync acknowledges success, the Adapter
publishes the requested control value as a linked optimistic Observation. Core
records the Command as `satisfied` without a confirmation read. For this
Adapter, success means cloud acceptance and an optimistic State update, not
device confirmation. The response must contain the outer result object with
zero outer and inner codes; the inner acknowledgement needs no further result
object. Any nonzero code classifies the response by its fixed protocol error.

Optimistic control values enter canonical State, history, and automation
triggers just like cloud readings. The existing APIs do not distinguish their
source. Only the requested control and its known side effects update: manual
mode also reports level 1 and power on; fan level also reports manual mode and
power on; auto/sleep mode reports power on. Other controls and sensor
availability remain untouched. PM2.5 and filter life always come from status
reads.

Periodic polls replace optimistic State, even when VeSync returns a stale
snapshot. A requested power-off can display off, roll back to on at the next
poll, and return to off when the cloud catches up. There is no holdoff or
desired State cache. A prior live Core 400S observation showed power status
lagging by about three minutes. A later rollback does not rewrite the retained
satisfied Command.

Core keeps the 10-second observed-operation deadline, while this Adapter stops
an outstanding mutation at its 5-second cutoff and discards the reply; Core
records `adapter_unhealthy` rather than a definite rejection. Check retained
outcomes before deciding to send another Command. The Adapter never
automatically resends a mutation, queues it for recovery, or replays it after
restart. An explicit provider error rejects the Command without publishing a
result State.

For an existing receipt, set `CORE` to the trusted Core HTTP base URL,
`COMMAND` to its `command_id`, and `ENTITY` to the target's discovered Entity
ID. Read the retained Command and current State:

```sh
curl -fsS "$CORE/v1/commands/$COMMAND"
curl -fsS "$CORE/v1/entities/$ENTITY"
```

If the receipt was lost, inspect `GET /v1/entities/$ENTITY/commands` before
deciding whether to send again. An ambiguous result is not permission to retry
automatically.

If a mutation's response is lost or malformed, the Adapter has no authoritative
accept/reject evidence. Core retains its existing `adapter_unhealthy` Command
transport-failure outcome, not a definite effect rejection. That outcome does
not prove whether the purifier changed; no mutation is replayed.

## Discovery and recovery

Acquisition runs immediately and waits one interval after each completed cycle.
Each cycle completes paginated discovery, then reads online supported Devices.
Request volume depends on the configured interval, online Devices, inventory
pages, login, and Commands. For example, at the 60-second default, one inventory
page and two online purifiers take three requests per cycle, about 4320 per day
before login and Commands. The [example configuration](../../configs/levoit.example.yaml)
defines the polling settings; they are not an official quota guarantee.

The VeSync protocol is unofficial. The Adapter's authentication, model aliases,
and Bypass V2 purifier methods follow
[pyvesync at commit `36e3a61`](https://github.com/webdjoe/pyvesync/tree/36e3a6198e323578eae698d583f7fbcfafc9e826/src/pyvesync),
not a published VeSync API.

Device identity derives from its VeSync CID, never its name. Renaming preserves
Hearth IDs, enablement, name overrides, Areas, and tags. Replacing hardware with a new CID
creates a new Device. Removing a purifier from the account marks its Entities
unavailable and removes its command routes; it does not delete history or disable
Entities. Re-adding the same CID restores its identity. A failed or partial
inventory does not prove removal.

A complete inventory establishes cloud access and Adapter health. An offline
purifier or failed status read affects its Entities without making another
purifier unavailable. Authentication or inventory failure makes Adapter health
unhealthy. Missing or malformed fields make their individual Entities
unavailable; valid siblings still update. Last-known State remains readable
through outages. Do not treat retained State as fresh evidence.

| Safe error class | Action |
| --- | --- |
| `authentication_rejected` | Check the private credentials file and restart |
| `unsupported_authentication` | Check account region/login requirements; MFA is not implemented. Restart after correcting |
| `session_expired` | Scheduled acquisition can renew the session; a failed Command is not replayed |
| `provider_throttled` | Wait for shared cooldown; do not repeatedly send Commands |
| `provider_unavailable` | Check connectivity; later cycles reassess |
| `invalid_response` | Cloud protocol or firmware may have changed; preserve sanitized evidence |
| `device_offline`, `device_missing` | Check power, Wi-Fi, and account membership |
| `measurement_unavailable` | Provider omitted or supplied an invalid field; last State is retained |

Adapter health and Entity availability reason codes use the suffix after
`adapter.hearth-adapter-levoit.`. HTTP attempts have five-second deadlines and
a 1 MiB decoded body limit. Redirects are not followed. Rate limiting applies a
shared cooldown to new cloud requests. Authentication rejection or unsupported
authentication blocks further login attempts until `hearthd` restarts. Shutdown
signals cancellation through `sdk.Turn.cancelled()`, cancels HTTP, closes Command
admission, discards pending replies, and joins the native worker before releasing
its controls; no mutation is replayed.

## Verify compatibility

Synthetic tests establish protocol handling and the Core journey, not
actual VeSync account or firmware compatibility. For a live check, provide
credentials through the private file and run `hearthd` with the household
config. Discover both Devices through `GET /v1/devices`, then inspect their seven
Entities through `GET /v1/entities`. Compare PM2.5, filter life, mode, and
settings with VeSync.

With the household's permission, record current settings, exercise each control
on both models, inspect retained Command outcomes and optimistic State, and
restore the original settings. Confirm restoration separately from later cloud
reads; optimistic success alone is not restoration evidence. Verify
offline/recovery behavior and unchanged IDs after restart. Record model,
firmware, and sanitized outcomes. Never record credentials, tokens, raw auth
traffic, or account identifiers. Unrun live checks remain a compatibility
limitation.
