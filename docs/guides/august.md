# August cloud lock monitoring

The August Adapter is a read-only monitor for explicitly selected US August
locks. It runs inside `hearthd` with Core through the shared SDK, without Home
Assistant, MQTT, Python, or 1Password. It uses the unofficial fixed
`https://api-production.august.com` service and passive `https://ps.pndsn.com`
subscriptions. Only `AUG-SL05-M01-G01` locks where the account has `superuser`
access are supported. Select each by its exact 32-digit hexadecimal ID, not its
name; similarly named or other account records are not selected automatically.

**Controls are blocked.** Lock Entities expose no `set` Operation, and
configuration rejects any lock that sets `commands_enabled` to true. This guide
does not authorize any physical operation.

**Monitoring is proven only against synthetic tests.** They cover restart,
retained identity, enablement, history, missing Devices, offline replacements,
and push reconnection. Compatibility with the live August service and PubNub
push is unverified; see [Limits of the evidence](#limits-of-the-evidence).

## Configure monitoring

1. Copy the [example configuration](../../configs/august.example.yaml) to a
   private location outside Git. Under `adapters`, set a unique `adapter_id`
   and the August `settings`. List 1–64 locks with unique `binding_key`
   values and exact 32-hex-digit `lock_id` values; matching ignores hex case.
   An optional `name` overrides the cloud display name and must be at most 128
   characters and not only whitespace. Omit `commands_enabled` or set it to
   false; any true value rejects configuration at startup. Do not reuse the
   example IDs.
2. Generate a UUID once, for example with `uuidgen`, and place it in
   `installation_id`. Preserve the same UUID across every restart. The value
   must be a non-nil UUID with hyphens in the standard positions. Replacing it
   can require another installation validation.
3. Create a private regular JSON file containing `{"email":"...","password":"..."}`.
   Give the `hearthd` process user read access and remove group and other permissions,
   for example mode `0600`. The file is read at startup, limited to 16 KiB, and
   must be a regular file rather than a symlink or URL. The email must contain
   `@`, the password must be non-empty, and password whitespace is preserved.
   Set `credentials_file` to the file's path. Never put the password or a
   verification code in flags, environment variables, YAML, or logs.
4. Start `hearthd` with the household configuration. Pass `--create` only when
   `sqlite_path` names a fresh database path; omit it on every later start. The
   example also selects an Agent provider, which requires its credential in the
   process environment before launch. The Adapter has no interactive
   authorization command or email-code flow: if the service reports
   `validation_required`, stop and resolve the installation validation
   separately before restarting.
5. Polling defaults to 5 minutes for status and 15 minutes for inventory/detail.
   `poll_interval` must be 1 minute–1 hour. `inventory_interval` must be at
   least the status interval and at most 1 hour. Polling, startup,
   authentication, recovery, and PubNub traffic all use upstream resources;
   these settings are not a vendor quota guarantee.

Adapter settings come only from the household YAML `adapters` entry; there are
no August-specific flags or environment overrides. Restart `hearthd` after
changing configuration or credentials and protect the configuration because
lock IDs and account context are private.

## Verify read-only monitoring

With an authorized account, selected lock IDs, and a running `hearthd`, set
`CORE` to the configured Core HTTP base URL and `ADAPTER` to the configured
`adapter_id`. These reads do not issue Commands:

```sh
CORE=http://127.0.0.1:8080
ADAPTER=august-home
curl -fsS "$CORE/v1/adapters/$ADAPTER"
curl -fsS "$CORE/v1/devices"
curl -fsS "$CORE/v1/entities?units=canonical"
```

Follow collection pagination and identify each selected lock's Device and its
Entities. Set `ENTITY` to a discovered Entity ID, then inspect its detail and
retained history:

```sh
curl -fsS "$CORE/v1/entities/$ENTITY"
curl -fsS "$CORE/v1/entities/$ENTITY/state/history"
```

Compare Adapter health, Entity availability, State, and observation times with
authorized read-only provider information. Missing or old evidence is not proof
of physical State. Investigate unavailable or absent Entities without sending
Commands or initiating physical transitions.

## Diagnose setup failures

Configuration validation fails startup with a fixed diagnostic and does not echo
rejected input. Check the installation UUID, lock IDs, `commands_enabled`,
interval bounds, and credential file permissions and JSON fields.

Adapter health and Entity availability reason codes use the suffix after
`adapter.hearth-adapter-august.`:

| Code | Operator action |
| --- | --- |
| `auth_rejected` | Check the configured account credentials. The Adapter blocks further login attempts until restart. |
| `validation_required` | The service considers the installation unvalidated. Resolve validation separately, then restart; there is no code-entry flow. |
| `session_expired` | Reauthentication failed. Inspect the account and service, then restart. |
| `throttled` | Wait for the account or service cooldown; do not run repeated login attempts. |
| `upstream_rejected` | The service refused that request. Check the installation and account before retrying. |
| `provider_unavailable`, `invalid_response` | Investigate service reachability or unofficial API compatibility. |
| `unsupported_model` | The selected lock is not `AUG-SL05-M01-G01`; its Entities remain unavailable. |
| `unsupported_role` | The account's lock record is not `superuser`; its Entities remain unavailable. |
| `device_missing`, `device_offline` | Check lock selection, account membership, and bridge power or connectivity. |
| `field_invalid` | The provider omitted or malformed a field. That Entity is unavailable while valid siblings remain separate. |

Unknown runtime failures keep fixed classifications rather than printing
dependency messages, credentials, file paths, or verification codes.

## What the readings mean

Each selected Device has `Lock`, `Door open`, and `Reported battery estimate`
Entities. Battery is a provider-reported percentage estimate, not a validated
remaining lifetime. DoorSense is independent of the bolt: a closed door does not
mean locked. `jammed` and `unknown` do not mean unlocked. Missing or invalid
fields do not become closed, unlocked, or zero; valid siblings remain separate
and the field's retained State is not new evidence.

A field is available only when exact-ID detail reports an operative, online
Bridge and valid evidence for that field. It is provider-reported reachability,
not proof of recent physical contact. Source timestamps may legitimately be old.
Each field's ordering high-water mark is kept independently in memory only;
after a restart there is no across-process source-order guarantee. Retained
State/history and operator overrides remain Core records, not new evidence from
a replacement. Push disconnects fall back to scheduled reads and
reconnection/resynchronization; there is no durable push replay or imported
activity history.

## Limits of the evidence

Synthetic tests do not prove August compatibility. Read-only research reached
account, inventory, and detail access and a passive PubNub handshake, but
observed no push event. Live push payloads, transition delivery, response
fields, timestamp comparability, and request framing are unverified. Lock
control needs its own live evidence, implementation, and a supervised trial
before any binding can enable it.
