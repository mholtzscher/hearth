# Control Hearth Devices from Apple Home

`hearth-adapter-homekit` exposes selected Hearth Devices to the Apple Home
app and Siri. It runs inside `hearthd` with Core through the shared SDK,
registers Adapter Functions but does not own Devices, and uses the same Core
Commands as the dashboard.

Software-controller and synthetic-device tests cover encrypted pairing,
characteristic writes, notifications, reloads, restart, and reset. iPhone and
home-hub compatibility still require household testing.

## Run the bridge

1. Copy the [example configuration](../../configs/homekit.example.yaml) to a
   private file outside Git. Under `adapters`, set a unique `adapter_id` and
   the HomeKit `settings`. Supply the selected Agent provider's credential in
   the process environment before launch; for the example's OpenAI selection,
   use `HEARTH_OPENAI_API_KEY`.
2. Create a private directory for the bridge's identity and set `data_dir` to
   its absolute path. The process creates missing directories with mode
   `0700`; an existing directory must be owned by the `hearthd` process user
   and have mode `0700`. Give the container user access if you run in a
   container. Use a different directory, Adapter ID, and TCP port for each
   bridge instance. Do not share the directory between instances.
3. From the checkout root, build and start `hearthd` with the configuration.
   Pass `--create` only for a fresh `sqlite_path`; if `sqlite_path` already
   exists, omit `--create`.

```sh
mise run blood-build
.data/blood-hearthd/bin/hearthd --config /path/to/homekit.yaml --create
```

The directory holds `bridge.json` (mode `0600`), setup credentials, pairing
keys, accessory identities, and one or more `hap` or `hap-*` pairing epoch
directories (mode `0700`). Adapter settings come only from the household YAML
`adapters` entry; there are no HomeKit-specific flags or environment overrides.
Restart `hearthd` after configuration changes.

| Setting | Meaning |
| --- | --- |
| `data_dir` | Required absolute private directory path; existing mode must be `0700` |
| `bridge_name` | Bridge display name, 1–64 characters; default `Hearth` |
| `listen_port` | HAP TCP port, `1024`–`65535`; default `21063` |
| `interfaces` | Interface names for mDNS announcements; default all interfaces |
| `resync_interval` | Snapshot refresh interval, `15s`–`10m`; default `60s` |
| `temperature_display_unit` | `celsius` (default) or `fahrenheit` |

The Adapter uses UDP 5353 for multicast DNS and TCP `listen_port`
(`21063` by default) for HAP. `interfaces` limits mDNS announcements to the
named interfaces. If Apple Home cannot add the bridge, check both discovery and
TCP reachability. A visible advertisement does not prove that the iPhone can
reach the advertised address. Use host networking or a network that forwards
mDNS multicast and advertises a reachable TCP port from the household network.
Do not forward either port from the internet. Keep Core's
`http_addr` on loopback or a trusted private network.

If the initial Core inventory read fails or the HAP listener cannot start, the
bridge reports the fault to Core and its Adapter worker exits. Fix the
dependency before restarting `hearthd`; the worker is not replaced
automatically.

## Choose Devices and pair

Ask the Hearth Agent to list HomeKit candidates, then explicitly expose the
Device you want. You can also invoke
[the same Functions over HTTP](../reference/adapter-functions.md#homekit-bridge).
The bridge does not expose a Device until you select it.

1. Invoke `list_accessories` with `{}` to find candidate Device IDs,
   `allowed_kinds`, proposed assignments, unresolved Entity roles, and
   unmapped Entities. An already exposed Device is absent from candidates.
   Unmatched or incompatible explicit assignments are rejected instead of
   guessed: use an Entity on that Device with a compatible role. Binary
   sensors require an explicit `contact`, `motion`, `occupancy`, or `leak`
   role; the bridge does not infer it.
2. Invoke `expose_device` with the canonical Device ID, optional `kind` and
   `name`, and optional `entities` assignments. Without `entities`, the
   bridge infers every assignment and refuses unresolved roles. An exposure
   reports success after the bridge has reloaded, not after Apple Home
   refreshes.
3. Invoke `pairing_info` while the bridge is unpaired. Treat both the setup code
   and the setup URI as credentials. Hearth retains the Function result in
   invocation history for 30 days, even after you pair. An Agent conversation
   that uses the Function can retain the result separately. After pairing,
   `pairing_info` reports status and controller count without setup
   credentials.
4. In Apple Home, choose **Add Accessory**. Select the discovered bridge and
   enter its setup code. Apple Home may show **Uncertified Accessory**; proceed
   only if you recognize the bridge you started.
5. To control the bridge away from home, configure an
   [Apple home hub](https://support.apple.com/en-us/102557) that can reach it.

Use `unexpose_device` to remove a Device. Exposure changes can briefly take the
whole bridge offline while HomeKit reloads. An accessory keeps its Hearth-owned
identifiers across reloads and restarts. If you remove and later re-expose it,
Apple Home may still drop its room, name, or automation assignments.

## Map ambiguous Entities

For a Device with several Entities of the same type, pass explicit assignments
in `expose_device`. For example, map the purifier's power and child-lock
Entities to `active` and `child_lock`, rather than guessing from their names.
For binary sensors, choose `contact`, `motion`, `occupancy`, or `leak`. Use
`inverted: true` when the upstream convention is opposite to the normal
mapping. For a contact that reports true when open, leave it unset. Assign a
PM10 reading to `pm10` yourself; the bridge cannot tell it apart from PM1 or
PM4. On a sensor, a PM2.5 reading needs the EPA PM2.5 scale and an AQI reading
needs the US AQI scale. No current Adapter marks a reading as US AQI, so `aqi`
is not available yet.

The bridge supports lights, switches and outlets, locks, window coverings,
thermostats, air purifiers, and sensors for temperature, humidity, light level,
carbon dioxide, air quality, contact, motion, occupancy, and leaks. Only
supported controls are exposed. Without a `mode` assignment, the bridge
presents a read-only Manual mode. A garage cover uses WindowCovering; the
bridge does not report obstruction status or certify that the door is
physically closed. A switch exposed as an outlet derives `OutletInUse` from
power state, not measured draw. Apple Home reports abnormal CO2 from 1000 ppm.

A color light uses its hue and saturation Entity, or else its RGB Entity, or
else its XY chromaticity Entity. HomeKit sets an RGB color at full value and
leaves dimming to the brightness Entity. An XY color outside the sRGB gamut
reads as fully saturated.

Any accessory also shows its Device's battery level when the Device reports
one, and Apple Home warns below 20 %. A battery alone does not make a Device
an accessory. If a Device reports more than one battery reading, the bridge
leaves them unmapped; assign one to `battery` yourself.

Zigbee2MQTT remote actions and Z-Wave Central Scenes become HomeKit buttons on
switch and sensor accessories. Single, double, and held presses can run Apple
Home automations; other events, such as triple taps and releases, are ignored.
Repeated held events are debounced to one long press per 2 seconds while held,
and release clears the debounce. Only switch and sensor accessories get
buttons, so a Z-Wave dimmer, whose Device kind is light, has none. A press more
than 30 seconds old when it reaches the bridge, such as one queued while Core
was down, is dropped.

A bridge upgrade can support Entities that an exposed Device already has. To
add them, invoke `expose_device` for the Device again with the same `kind`
that `list_accessories` shows, and the same `name` if you set one. Omitting
`kind` falls back to the default kind, so an outlet becomes a switch, and
omitting `name` removes your name override. Omitting `entities` infers every
assignment again, as for a new Device; to keep explicit assignments, pass the
complete list instead. If inference fails, the call fails without changing the
saved exposure. The accessory keeps its identifiers, so Apple Home should keep
its room, name, and automation assignments.

## Read faults and keep pairing data

The bridge rejects controls for an unreachable or disabled Entity and does not
create or retry Commands. It may acknowledge a HomeKit request before Core
confirms a Command. If a Command fails, use Hearth's Command history and
current State to determine what happened before trying again. A timeout does
not prove that a physical action did not happen.
[Levoit](levoit.md#optimistic-control) can report optimistic State that changes
again on a later poll.

Stop `hearthd` before copying `data_dir`. Back up the entire private
`data_dir` as one unit: `bridge.json`, setup credentials, pairing keys,
accessory identities, and every active and retired `hap` or `hap-*` epoch
directory. Preserve directory and file permissions, ownership, and structure.
Restore it only while the bridge is stopped and into one bridge instance; do not
merge stores or restore it into a second instance. A complete stopped backup preserves pairings,
identifiers, and Apple Home assignments without a pairing reset or re-pairing.
Do not delete or replace `data_dir` to reset pairing; use `reset_pairing`.
The bridge never writes credentials to logs.

To start over, call `reset_pairing` with its exact confirmation string,
`reset_all_homekit_pairings`. This disconnects every paired controller and
creates new setup credentials and a new pairing generation. Apple Home treats
the replacement as a new bridge. Exposures and allocated identifiers are
retained. Review locks in the exposure list before pairing it again. Function
history retains the new setup credentials for 30 days.
