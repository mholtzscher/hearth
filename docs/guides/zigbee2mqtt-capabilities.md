# Extending Zigbee2MQTT capabilities

Hearth maps **capabilities, not device models**. Zigbee2MQTT already describes
most device differences through exposes. Another model with the same supported
exposes normally needs a captured regression fixture, not a new mapping.

## Where to change code

| Change | Location |
| --- | --- |
| Read-only ambient numeric capability | `numeric` records returned by `ambient()` in `blood/adapters/zigbee2mqtt/src/planner_sensor.blood` |
| Read-only smart-plug electrical capability | `numeric` records returned by `electrical()` in the same file |
| Read-only binary capability | `binary_sensors` calls in `supplements()` and `binary_kind` in `blood/adapters/zigbee2mqtt/src/planner_sensor.blood` |
| Observable relay numeric setting | `number_setting` calls in `relay_attributes()` in `blood/adapters/zigbee2mqtt/src/device_plan.blood` |
| Read-only `action` Event source | `action_event` in `blood/adapters/zigbee2mqtt/src/planner_sensor.blood` |
| Light/color composition or dependency | `blood/adapters/zigbee2mqtt/src/planner_light.blood` |
| Relay family gating | `primary()` and `relay_attributes()` in `blood/adapters/zigbee2mqtt/src/device_plan.blood` |
| New State/Command conversion | Codec in `entity_plan.blood`, with State decoding in `state.blood` or wire values in `commands.blood` |

The mapping tables and planners are ordinary Blood code. There is no JSON
schema, compiler, strategy registry, evaluator, runtime catalog dependency, or
override engine. Changing a mapping requires rebuilding the daemon, just like
other code.

## Add a numeric sensor

Add one `numeric` record to the appropriate planner list, using captured
expose evidence:

```blood
numeric("humidity", "humidity", "Humidity", .RelativeHumidity, "%", 100.0),
```

- `name` and `unit` match exactly; an empty unit matches only an expose with no
  unit.
- The State property and endpoint come from inventory, not the record.
- `key` determines stable Entity identity. Do not rename existing keys casually.
- Ambient sensors use fixed 0–`maximum` table bounds and visit all matching
  roots in inventory order. Electrical sensors require exactly one matching
  root expose; valid upstream bounds win, both absent use the table's fallback
  envelope, and malformed or partial bounds omit only that sensor.
- Both use `measurement` and `sdk.NumericSupport`: numbers retain fractional
  values, support validates their range, publish access is required, set access
  is forbidden, and get access alone enables refresh. These rules do not become
  per-record options.
- Temperature keeps its milli-Celsius constructor; its support is
  `{"state":{},"operations":{}}` and its State schema declares the fixed
  canonical unit (`mCel`). Link quality keeps exact-integer decoding and
  device-wide unique-root selection. A different conversion is code, not an
  expression in a table.

Fixed-unit measurement types declare their canonical schema behavior — a
temperature plan emits support `{"state":{},"operations":{}}` — whereas a
generic numeric sensor keeps its configurable `unit`, quantity kind, and bounds
in the record and declares them per Entity. Either way the State value stays a
plain JSON number and the `operations` object stays empty, so the Entity is
read-only.

Ambient illuminance is a record in the same `ambient()` list: exact expose name
`illuminance`, exact unit `lx`, and a fixed 0–1000000000 lx validation envelope
because Zigbee2MQTT omits ambient bounds. Its non-empty, Device-unique State
property still comes from inventory. It uses the same `measurement` rules
(publish required, set forbidden, get access alone enabling refresh), so it
needs no new constructor.

`plan_device` in `blood/adapters/zigbee2mqtt/src/inventory.blood` calls
`primary(idx, "light")`, falls back to `primary(idx, "switch")` as a relay, and
then runs `supplements(idx, mut plans)`. `supplements` runs the temperature,
ambient numeric, binary, link-quality, and action planners directly. There is no
planner interface, registry, or empty planner object.

Planner order is observable. An eligible light family takes precedence over a
switch/relay and keeps Device kind `light`; without an eligible light, an
eligible switch keeps kind `relay`, and otherwise the Device is a `sensor`.
Supplemental sensors never change the kind, so a light that also reports
occupancy stays a light while an occupancy-only Device is a sensor. Within the
sensor family, temperature comes first, then humidity, illuminance, and battery.
Binary Entity keys follow in this order:
`occupancy`, `contact`, `waterleak`, `vibration`, `batterylow`, `tamper`.
Link quality follows the sensor family, then the read-only action Event. Relay
power and power-on behavior precede electrical sensors, then numeric settings,
then reset. Family precedence and color/power dependencies remain explicit in
the existing planners.

After the light roots, the planner adds device-wide Power-On Behavior, Effect,
then Gradient Scene. The latter two map writable root enums `effect` and
`gradient_scene` to stateless `hearth.enumaction/v1` Entities. The set bit is
required, so access 2 and 3 both qualify. Trigger names preserve discovery order
and spelling (up to 128 choices). A trigger sends the selected name under the
exposed property on `/set` and completes as `dispatched`. Published values are
ignored; neither action requests a refresh or matches State.

## Add a read-only binary sensor

A binary reading is boolean, so it uses the generic read-only
`hearth.binarysensor/v1` type rather than a numeric table. Add one
`binary_sensors` call to `supplements()` in `planner_sensor.blood`, using
captured expose evidence:

```blood
binary_sensors(idx, mut sensors, "occupancy", "Occupancy")
```

If the expose has a known semantic kind, update `binary_kind` in the same file;
otherwise the Entity stays generic.

- The expose name argument selects the capability and must match the expose name
  exactly; it is not a wildcard.
- The State property, endpoint, and declared `value_on`/`value_off` scalars all
  come from inventory, never from the call. The State property is the MQTT
  route, so a differently named non-empty property is an alias, not a mismatch.
- The Entity key removes underscores from the expose name. Do not rename existing
  keys casually.
- Planning visits every retained root in inventory order. Two roots of one
  capability on distinct resolved endpoints keep distinct `-ep<N>` keys; only
  same-key duplicates are removed by per-contribution deduplication.

An eligible root is a resolved binary expose whose name matches the call and
that has publish access and no set access (`(access & 3) == 1`), has a
non-empty Device-unique State property, and has present distinct
`value_on`/`value_off` scalars. Those
declared scalars, not an assumed boolean, define decoding: `true`/`false`,
`"ON"`/`"OFF"`, and `1`/`0` each decode exactly when the expose declares
them, and any other value is a per-property decode issue that leaves valid
siblings intact.

`binary_kind` sets [`state.binary_kind`](../../blood/hearthd/src/core/devices/sensor_mapping.blood)
only for these exact expose names and boolean pairs, including on named
endpoints:

| Expose name | `value_on` (Hearth `true`) | `value_off` (Hearth `false`) | `binary_kind` |
| --- | --- | --- | --- |
| `contact` | `false` (open) | `true` (closed) | `contact` |
| `vibration` | `true` (vibrating) | `false` (still) | `vibration` |

For every other eligible expose, including reversed pairs, numbers, and strings,
the adapter sends `{"state":{},"operations":{}}`. It still decodes `value_on`
as `true` and `value_off` as `false`.

Back up SQLite before upgrading or changing a device's inventory. Once Core
accepts a kind, every later registration must repeat it; a changed inventory
that omits the kind fails that Device's registration and its Entities are not
updated. Restore the verified expose declarations or use a version that
preserves the kind. Older binaries also reject registrations that include
`binary_kind`. To downgrade, restore the pre-upgrade backup with matching
daemon and web versions. Account for writes since the backup before restoring
it.

`binary_sensors` and its plan helper create no command route. Get access alone
controls startup `/get`. An absent, non-scalar, or identical on/off pair, an
empty property, a foreign claim on the property, or set access omits only that
Entity without affecting valid siblings. The contribution is supplemental, so a
light or relay that also reports a binary reading keeps its actuator kind and a
binary-only Device is a sensor.

Discovery requires a matching planner call. A new model with the same declared
expose needs only a captured regression fixture.

Captured Zigbee2MQTT 2.14.4 inventory on 2026-12-18 established the mapped
binary exposes on five devices; all are publish-only (access 1):

- Aqara MCCGQ11LM, Visonic MCT-340 E, and SmartThings F-MLT-US-2 declare
  `contact` with `value_on: false`. The Entity is named **Contact Open**:
  raw `false` means open (Hearth `true`), and raw `true` means closed (Hearth `false`).
- Aqara SJCGQ11LM exposes `water_leak` (Entity key `waterleak`) and Third Reality
  3RVS01031Z exposes `vibration`. Both declare `value_on: true`.
- SJCGQ11LM, MCT-340 E, and F-MLT-US-2 expose `battery_low` (key `batterylow`).
  The latter two also expose `tamper`. Hearth `true` means low battery or tampering.
  State alone creates no Entity: 3RVS01031Z reports both properties but exposes neither.

The sanitized SmartThings F-MLT-US-2 and Third Reality 3RSNL02043Z shapes are
exercised in [`inventory_tests.blood`](../../blood/adapters/zigbee2mqtt/src/inventory_tests.blood).
The 3RSNL02043Z fixture is a handcrafted minimal sanitized shape of a 2026-09-11
passive capture from the night light on host Wanda (`software_build_id`
`v1.00.86`). Sanitization changed only the IEEE address, friendly name, and
description; model, vendor, build, expose nesting, expose
type/name/property/access, units, enum values, declared binary
`value_on`/`value_off`, numeric bounds, and the reported values are retained. The
capture reported nine Entities on a light Device in planner order — power,
brightness, colorxy, colormode, poweronbehavior, effect, illuminance, occupancy,
linkquality — and the live payload reported illuminance `20` and occupancy
`true`. This is passive evidence for discovery, support, and State translation
only: no physical command was exercised, and occupancy and illuminance are
read-only.

## Add a numeric setting

Add one `number_setting` call to `relay_attributes()`:

```blood
number_setting(idx, "led_brightness", "LED Brightness", .Brightness, "%")
```

Settings require a unique root, exact unit, publish/set/get access, and valid
upstream bounds with minimum less than maximum. The shared helper handles
fractional values, wire property, refresh, and matching. No new translator is
needed for this class of setting.

## Map a read-only action event

Buttons and remotes report named occurrences through a top-level `action` enum
expose. Hearth maps the single device enum expose named `action` — at the
device root or on one named endpoint, which yields an endpoint-scoped Entity —
with publish-only access (`access == 1`), a device-unique `action` or
`action_*` property covered by Zigbee2MQTT's cache exclusion, and a resolvable
endpoint to a `hearth.enumevent/v1` Entity. A second root `action` enum is
ambiguous and omits the capability. The discovered `values` array passes through
unchanged as the Event name support, so the generated facade rejects a name
outside the canonical slug pattern and the Entity is omitted rather than
registered with partial support. The Entity claims no State, requests no startup
`/get`, and creates no command route; the contribution is supplemental, so a
standalone button keeps the sensor kind.

Freshness depends on verified Zigbee2MQTT behavior. Zigbee2MQTT 2.14.1
`lib/state.ts` lists `action` and `action_.*` in `CACHE_IGNORE_PROPERTIES`, and
`State.set` removes those properties before persisting its State cache or
sending later cache-expanded and startup-cache messages. Broker-retained live
messages can still contain `action`, so Hearth independently ignores every MQTT
message marked retained for occurrences. Each non-retained message with a
present, supported `action` is exactly one occurrence; repeated identical
reports are never value-deduplicated. An action report that arrives before MQTT
routes are active is queued as its own occurrence, in arrival order, and replayed
exactly once when routes activate; it is never coalesced with a sibling action
report, and a later battery-only report on the same topic cannot erase it.
Queued occurrences live only in that connection's memory: the pending queue is
bounded by [`queue.blood`](../../blood/adapters/zigbee2mqtt/src/queue.blood),
with ordinary topics coalesced per topic, so it is a short-lived pre-activation
buffer, not a durable outbox. If admitting a message would exceed the bound, the
adapter never drops a chosen occurrence silently; it ends the MQTT generation,
reports the adapter unhealthy, and reconnects with backoff so the next generation
resynchronizes from retained bridge topics. An absent, empty, null, malformed, or
unsupported action emits nothing and never suppresses a valid sibling State
observation from the same message. If a future Zigbee2MQTT version caches actions
again, later non-retained State reports could repeat a stale action; update the
compatibility evidence before claiming support for that version.

The sanitized Third Reality `3RSB22BZ` button fixture in
[`inventory_tests.blood`](../../blood/adapters/zigbee2mqtt/src/inventory_tests.blood)
and the buffered-occurrence tests in
[`adapter_tests.blood`](../../blood/adapters/zigbee2mqtt/src/adapter_tests.blood)
model the 2026-09-10 capture (Zigbee2MQTT 2.14.1, `software_build_id`
`v1.00.35`): identity fields are sanitized, while model, vendor, build, expose
shape, and values are retained. It exposes `action` with values
`[single, double, hold, release]` alongside numeric battery and linkquality.

## Prove a change

1. Capture inventory and State/Command evidence for the device. Add or extend a
   fixture in `blood/adapters/zigbee2mqtt/src/inventory_tests.blood` or
   `state_tests.blood`; never infer a vendor quirk solely from a model name.
2. Add literal expectations for identity, support, ordering, MQTT properties,
   representative values, and rejected malformed inputs. Do not calculate expected
   results from the production table.
3. Run `mise run blood-test`. Existing discovery, command, refresh, and
   reconciliation tests must continue to pass. See [testing](testing.md).

The inline fixture mutations in `inventory_tests.blood` and `state_tests.blood`
exercise alias, bound, and malformed cases against the production planners.
Literal device contracts remain independent of the mapping tables. Synthetic
extension examples do not add unverified production capabilities.

## Deliberate limits

The typed catalog keeps repetitive capability data without a separate profile
language for gates, sources, dependencies, strategies, and overrides. A second
planning language would make authors learn another system without adding device
support.

There is no speculative vendor/model/build override mechanism. If a captured
quirk cannot be represented by existing exposes, add the smallest explicit
Blood correction alongside the affected planning code and its fixture. Only
extract shared machinery once repeated real cases demonstrate what needs to vary.
