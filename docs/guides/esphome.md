# Connect ESPHome devices to Hearth

This guide is for an operator connecting ESPHome Native API devices to Hearth
and checking discovery without sending device Commands. `hearthd` hosts the
ESPHome Adapter in the same process as Core, using the household `adapters`
configuration. Device Builder remains responsible for firmware and updates; no
Home Assistant bridge is required.

Home Assistant can remain connected during device-by-device migration if the
firmware permits another Native API client. Check `api.max_connections` and
leave capacity for both systems.

## Configure devices and credentials

Copy the [example configuration](../../configs/esphome.example.yaml) to a
private file outside Git and edit its `adapters` entry under `settings`. Use a
unique `adapter_id` for each Adapter instance. Pass the file with
`hearthd --config` and restart after changing devices or keys. Adapter settings
come only from the household YAML; there are no ESPHome-specific flags or
environment overrides. The example also selects an Agent provider, which
requires its credential in the process environment before launch.

The example enables mDNS discovery and contains illustrative MAC addresses, a
blocklist, and key paths; replace or remove the examples. The blocklist wins
over discovery and static entries and makes previously owned Entities
unavailable without deleting them.

For discovery, enable `discovery.enabled`. Add MAC-keyed `devices` entries
without `address` for encryption keys or include/exclude overrides. Discovery
uses resolved IP addresses and needs multicast on the host's interfaces.
Container bridge networks and VLANs may need host networking or an
operator-managed mDNS reflector. An mDNS removal withdraws that discovered
endpoint and closes its live connection.

For a static device, specify its colon-separated MAC and `address`. Use a fixed
IP or unicast DNS name, not a configured `.local` address. A static address
remains authoritative even when discovery is enabled. Its default port is 6053;
an optional `port` entry overrides the advertised or default port. A device
entry with no `address` can also override `port` for discovery.

Encryption is the default. For each encrypted device, put its base64
`api.encryption.key` in a separate private regular file readable by the
`hearthd` user and set `encryption_key_file` to the path. Remove group and
other permissions, for example mode `0600`; the file is limited to 4096 bytes
and must decode to a 32-byte key. Keep the key out of Git, YAML values, command
arguments, shell history, and logs. Restart `hearthd` after changing
configuration or rotating a key. Password-protected Native API devices are
unsupported.

Plaintext exposes readings and controls to the network. Use it only on a trusted
network, with explicit `insecure_plaintext: true` on a static device or
`discovery.allow_insecure_plaintext: true` for discovered devices. A discovery
permission does not authorize static plaintext. mDNS and MAC addresses are not
authentication. An encrypted advertisement without a key is skipped, and a
failed encrypted connection never falls back to plaintext.

## Start and inspect

Supply the selected Agent provider's credential in the process environment
before launch; for the example's OpenAI selection, use
`HEARTH_OPENAI_API_KEY`. Keep the value out of YAML, command arguments, and
shell history. From the checkout root, build and start `hearthd` with the
household configuration. Pass `--create` only for a fresh `sqlite_path`; if
`sqlite_path` already exists, omit `--create`.

```sh
mise run blood-build
.data/blood-hearthd/bin/hearthd --config /path/to/esphome.yaml --create
```

Use the configured Core HTTP address. The example uses
`http://127.0.0.1:8080`. These reads do not send device Commands:

```sh
CORE=http://127.0.0.1:8080
curl -fsS "$CORE/v1/adapters/esphome"
curl -fsS "$CORE/v1/devices"
curl -fsS "$CORE/v1/entities?units=canonical"
```

Each list response holds one page. If it has `next_cursor`, repeat the same
request, keeping its filters, with `cursor=<next_cursor>` added to the query string.
Inspect Entity support, State, and availability before any separately
authorized operation. Stop `hearthd` with Ctrl+C.

Device connection failures withdraw that Device's Entity availability without
deleting registrations; Adapter health is separate. A restarted Adapter leaves
previously owned discovered Entities unavailable until rediscovery. A static
device does not depend on mDNS.

Identity uses MAC, platform, and upstream entity name. Address changes preserve
identity, but a firmware entity rename creates a new Entity and leaves the old
one unavailable. Retarget dashboards and Automations after a rename. Overrides
cannot enable unsupported types.

`include` and `exclude` entries use exact `platform/name` references for
advertised entities. An entry that matches no advertised entity is unmatched
and has no effect. Include entries can select disabled-by-default or
configuration/diagnostic entities. Configuration rejects a reference listed in
both lists. See [architecture](../architecture/architecture.md), the
[Entity schemas](../../blood/sdk/entitytypes/), and
[ESPHome thermostats](esphome-thermostat.md) for capabilities and operation
details.

## Understand control evidence and safety

An ESPHome socket write permits Command acceptance only after the Adapter
confirms the native write completed; a matching reported State received on the
same live connection links to the Command and satisfies it. The Adapter does
not reuse cached State, so an already-matching value still needs a fresh
matching report before the deadline. Neither acceptance nor a matching report
proves a physical effect. Reconnects discard earlier evidence and do not replay
Commands. Synthetic Native API tests do not establish physical auto-discovery
or device behavior; the thermostat guide describes its unverified physical
discovery and control.

Ratgdo cover position can be timing-estimated and needs travel calibration.
An initial idle/zero report or a satisfied position Command does not prove the
door is closed or secure. A `stop` Command is dispatched, not proof of stopped
motion. A delayed pending write can let a queued stop expire before it is
written, and expired work is discarded without acceptance. Stop clears earlier
cover evidence once written, so earlier accepted position Commands may time
out. It is not an emergency-stop guarantee.

Ratgdo **Lock remotes** is remote lockout, not a physical deadbolt. Firmware can
report a requested change without confirming enforcement. Do not treat a
satisfied Command as proof that remotes are disabled. No live garage-door or
lockout Command validated this implementation.

## Troubleshoot

Adapter health and Entity availability reason codes use the suffix after
`adapter.hearth-adapter-esphome.`. A working Adapter can be healthy while an
individual Device is unreachable.

- For an undiscovered device, check multicast reachability, VLAN or container
  boundaries, the blocklist, and its advertised MAC. A static address avoids
  mDNS but needs its own credential or explicit plaintext opt-in.
- For `encryption_key_required`, supply the correct private key file and
  restart. Never work around an encrypted connection failure by assuming
  plaintext is allowed. `encryption_key_rejected` means the Noise handshake
  rejected the configured key; `plaintext_rejected` means the peer refused a
  plaintext connection.
- `discovery_pending` means a previously owned discovered MAC has not been
  rediscovered; `device_not_configured` appears when discovery is disabled and
  no static entry exists. `device_blocked` means the blocklist wins;
  `device_unreachable`, `device_identity_mismatch`, and `incompatible_api`
  report connection, MAC, or protocol failures.
- `deep_sleep_unsupported` means the firmware advertises deep sleep;
  `planning_failed` means the device's inventory could not produce a valid
  Entity plan; `entity_missing` marks previously owned Entities no longer
  advertised.
- Check per-device availability for omitted capabilities. Deep-sleep-capable
  firmware, sub-devices, and assumed-state switches, covers, and locks are
  unsupported. For climate-specific omissions and evidence, use the thermostat
  guide.
