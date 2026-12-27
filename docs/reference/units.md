# Quantity metadata and read units

Hearth stores State, history, Commands, and Automation operands in canonical
units. Entity-detail and numeric aggregate-history reads return canonical and
display representations together. Display uses Core's configured
`household_unit_system` (`metric` or `us`). This changes
presentation, not stored data. Clients format the returned numbers without
converting them again.

## Read representations

These operations return household-unit readings by default:

- `GET /v1/entities`.
- `GET /v1/devices/{device_id}`, for each embedded Entity.
- `PATCH /v1/entities/{entity_id}`, for the returned Entity.

Add `?units=canonical` to select the original canonical numbers instead. MCP
Entity and history reads (`get_entity`, `list_entities`, `get_device`, and
`query_entity_state_history`) accept the equivalent optional
`units: "canonical"` argument. Omit the option for household units; there is no
display opt-in flag or per-read choice of metric versus US. An unknown `units`
value is invalid.

Both modes retain the full response envelope, evidence, and pagination, and
return only one set of readings. Cache entries must distinguish the requested
representations. Raw observation audit history, Device Facts, Automation
definitions, and internal evaluations remain canonical.

Entities include a `quantities` object keyed by the numeric field's State JSON
Pointer. The empty key denotes a scalar root. Each entry describes the number
at that field's existing path; it does not duplicate the number:

```json
{
  "quantities": {
    "": {
      "unit": "[degF]",
      "label": "°F",
      "fraction_digits": 1
    }
  }
}
```

This is an excerpt for a temperature Entity, not a replacement Entity body.
Canonical `21500 mCel` is returned as approximately `70.7` in `state.value` for a
US household. The same read with `units=canonical` returns `21500` and metadata
describing `mCel`. Integer milli-Celsius schemas describe canonical State, not
the display representation. Support remains canonical and must not be used to
interpret converted values or bounds; use the response metadata.

The metadata remains available when `state` is null. A numeric setting that
holds a choice omits its numeric value from the State tree and reports the mode
and choice; where pointer metadata is returned, it still describes `/value`.
Non-numeric fields are unchanged. Declared `range` bounds use the same unit as
their reading. `fraction_digits` is formatting advice, not measurement accuracy
or numeric rounding in the API. State validation limits alone do not declare a
presentation range. For example, the fixed temperature schema has validation
limits but no declared range. These pointer-keyed quantities apply to collection,
embedded Device, and PATCH responses. Entity-detail and aggregate-history
responses use the inline paired shape below. Null metrics remain gaps, never
zero.

A numeric field whose Entity declares a [scale](../../blood/sdk/entitytypes/state-field-annotations.schema.json)
also carries `scale`, already resolved: a standard is expanded to its bands, and
each band's `from` uses the same unit as the reading, like `range`:

```json
{
  "unit": "index", "label": "index", "fraction_digits": 1,
  "range": {"minimum": 0, "maximum": 500},
  "scale": {
    "kind": "continuous", "standard": "us_aqi",
    "bands": [{"from": 0, "words": "Good", "concern": "normal"}, {"from": 51, "words": "Moderate", "concern": "elevated"}]
  }
}
```

The excerpt shows two of the six bands. Entity-detail display readings carry the
same `scale`; canonical readings and history metrics do not.

### Paired canonical and display reads

`GET /v1/entities/{entity_id}` always returns both representations
from one retained Observation. It replaces `state.value` and
top-level `quantities` with two trees inside the same State evidence envelope:

```json
{
  "state": {
    "observed_at": "2026-11-14T21:02:40Z",
    "canonical": {"value": 20000, "unit": "mCel"},
    "display": {"value": 68, "unit": "[degF]", "label": "°F", "fraction_digits": 1}
  }
}
```

This synthetic fragment omits Entity metadata and the State's shared
`observation_id`, `adapter_received_at`, and optional `source_updated_at`.
Those fields remain on State, not on either representation. A never-observed
or stateless Entity still returns `state: null`.

Composite Entities have matching field trees under `canonical` and `display`.
Each numeric field becomes a reading object with `value` and `unit`; display
readings also carry `label`, `fraction_digits`, and a declared `range` when
available. Non-numeric values remain plain strings and booleans. Optional fields
stay absent in both trees. Forecasts preserve their period arrays and wrap each
available numeric measurement in the same way.

`POST /v1/entities/{entity_id}/state/history` aggregates once
and returns both forms of those statistics. Each bucket retains one `range`
and contains `canonical: {unit, metrics}` and
`display: {unit, label, fraction_digits, metrics}`. An unbucketed summary has
those same groups on its shared result envelope. Metric names, null gaps,
coverage, and bucket boundaries are shared; the ordinary top-level `quantity`
and bucket `metrics` are not returned. The encoded-size limit includes both
representations.

Neither representation is rounded for display. Clients use `fraction_digits`
only when formatting. Keep the complete response as one cache entry so a
refresh cannot pair a new displayed reading with an older formula input.

These two operations have one response shape and no `include` or `units`
selector. Clients select `canonical` for calculations and `display` for
presentation. Entity collections, embedded Device Entities, PATCH responses,
and MCP retain their existing representation-selection behavior.
This is a breaking detail/history contract change: deploy matching Core and web
together, and migrate external consumers before upgrading. Removed query flags
do not restore the previous response shape.

### Forecast snapshots

Hourly and daily forecast Entities also use backend household projection.
Their measurement names are unit-neutral and identical in canonical and household
reads. Canonical units are declared by the contracts, not encoded in the names:

| Period property | Canonical unit |
| --- | --- |
| `temperature`, `apparent_temperature`, `temperature_min`, `temperature_max` | `Cel` |
| `precipitation_probability`, `humidity`, `cloud_cover` | `%` (0–100) |
| `precipitation_rate` | `mm/h` |
| `pressure` | `hPa` |
| `wind_speed`, `wind_gust` | `m/s` |
| `wind_direction` | `deg` |
| `uv_index` | `index` |

Collection, embedded Device, and PATCH metadata uses concrete period pointers, such as
`quantities["/periods/0/temperature"]`. Each entry describes that returned field;
there are no wildcard pointers or duplicate readings. Omitted measurements stay
absent. Timestamps, dates, conditions, source summaries, period order, and
Observation evidence are unchanged. A null forecast State has an empty quantities
map because there are no period indices yet.

For example, a US detail read returns `display.periods[0].temperature` as
`{value: 36.5, unit: "[degF]", label: "°F", fraction_digits: 0}` alongside
`canonical.periods[0].temperature` as `{value: 2.5, unit: "Cel"}` inside State.
Collection and embedded Device reads retain pointer-keyed quantities and the
`units=canonical` selector. Canonical reads keep canonical units and values
without household projection. SDK ingestion and retained State use these same
neutral names and canonical units. Forecast Function results also use neutral
names, but remain canonical and are not projected.

Forecast canonical temperatures use `Cel`, unlike current-condition temperature
Entities' `mCel`. Both use the shared affine engine and household policy. Forecast
temperature and precipitation-probability metadata recommend zero fraction digits
for compact card labels without rounding API values. Forecast arrays do not
become selectable scalar fields or aggregate-history sources.

### Daily outlooks

A `hearth.dailyoutlook/v1` Entity declares its series in support rather than in
State annotations. Core projects its period cells like forecast cells, taking
each quantity from support instead of a Core table. Each series
declares a canonical `unit`, a `quantity_kind`, a `minimum` and `maximum`, and a
scale. An optional `detail` declares the same quantity facts without a scale.

Each present cell has metadata at a concrete pointer:
`quantities["/periods/<i>/values/<series key>"]` for a value and
`quantities["/periods/<i>/details/<series key>"]` for a detail. A value's
metadata carries its series' range and resolved scale, with band starts converted
like the value. A detail's metadata carries its range and no scale. Absent cells
stay absent and have no metadata. Dates, period order, and series keys are
unchanged. Canonical reads keep canonical values and return the same pointers, and
a null State has an empty quantities map.

For example, a US detail read of a series in `Cel` returns
`display.periods[0].values.heat` as `{value: 95, unit: "[degF]", ...}` with its
scale's band starts in °F. A `category_level` series has unit `1` in every unit
system. Outlook arrays do not become selectable scalar fields or aggregate-history
sources.

## Writes are always canonical

The `units` option controls responses only. Command parameters and Automation
operands must satisfy their canonical contracts. Use the detail response's
`state.canonical`, or request `units=canonical` on collection/Device reads, before
using a State value as a write input; never copy a household-unit reading into a
canonical write. Metadata PATCH does not write State and retains its existing
single-representation response. Receipts without Entity readings
do not gain projection behavior.

Unit-aware threshold authoring is a separate feature. This change does not
convert saved operands, change exact comparison/equality, or round Adapter input
to a common normalization policy.

## Quantity kinds

Numeric field schemas declare a fixed `quantity_kind` or reference
`support.state.quantity_kind` for generic numeric sensors and settings. The kind
describes meaning rather than just dimension: precipitation rate displays in
inches/hour while speed displays in miles/hour for US households.

Hearth validates the bounded kind vocabulary and compatible canonical unit codes
against the [SDK quantity kinds and unit rules](../../blood/sdk/src/numeric.blood).
Kinds describe meaning rather than identifying a particular field: particle
size or chromaticity axis, for example, is identified by the Entity name or field
pointer. Unknown generic measurements may remain unclassified; Core does not
infer meaning from mutable names or unit dimensions.

An existing generic field can acquire a previously absent kind once. Thereafter
ordinary registration cannot change or remove it. Invalid kinds, incompatible
units, and immutable-interpretation changes reject the registration batch without
partial edits. Existing unit immutability remains unchanged. No value migration
or new metadata database column is required.

## Conversion boundary

The backend applies positive-affine transforms (`display = canonical * scale + offset`)
from a small supported table for temperature, speed, pressure, precipitation
depth and rate, and `10*-4` chromaticity coordinates. Scale is positive and
finite; converted results must be finite, and threshold authoring rejects a
non-finite inverse result. Household unit selection, labels, and precision are
separate formatting policy. Display conversions do not alter Adapter ingestion
constants or source-specific rounding and rejection rules.

Core aggregates history canonically before conversion. Positive-affine conversion
preserves min/max ordering and arithmetic sample means. A sample mean for hue or
wind direction is still arithmetic; it is not a circular mean. Precipitation
counter summaries do not become precipitation totals over a window by summing
cumulative readings. Forecast Function outputs have separate canonical-unit schemas
and are not projected by this Entity-read feature.

Weather cards use paired reads. They display household values and evaluate
condition words, Beaufort forces, and pressure tendencies against the canonical
values from the same response. The frontend does not convert units, and the
cards show no feels-like or dew-point temperatures.
See [weather cards](dashboards.md).

## PM2.5 unit handling

The Goose 36 schema already includes migration 33, which rewrote numeric sensors
registered under the `pm25` Entity key with unit `ug/m3` and no quantity kind to
`µg/m³` and `particulate_matter`. Other keys, including `voc`, are untouched.
Stored Observation and rollup values do not change: only the displayed unit label
changes. `hearthd migrate` copies those retained rows unchanged. Current Levoit,
ESPHome, and HomeKit registrations use `µg/m³` and `particulate_matter`; custom
scripted `pm25` descriptors using the old spelling must be updated to that pair
because the converter does not rewrite them.

## Deployment and rollback

This is a breaking default-read contract change. Canonical and household reads
use identical field paths, including forecasts. Run matching `hearthd` and web
releases and update external numeric consumers to use the paired detail/history
trees, or returned metadata and `units=canonical` on collection/Device reads.
Older clients that still perform household conversion can convert twice.

Forecast contracts use unit-neutral names and canonical units; old suffixed
names are not accepted aliases. The Goose 36 schema already contains migration
32's rename in current forecast State and its backing Observation. Older audit
rows, Automation evidence, and pinned Function results were not rewritten and
may retain the old names. New Function invocations use the corrected descriptor
and result shape. Review saved Automation expressions and external consumers
that reference the old keys; conversion does not rewrite their definitions.
Offline conversion drops transport outboxes and Fact receipts, and it does not
infer an Entity contract from orphaned JSON field names.

Back up SQLite before upgrading. `hearthd migrate --from SOURCE --to TARGET`
accepts only a stopped Goose 36 original and writes a new marked file without
modifying the source or replacing an existing target. Keep the untouched source
for rollback and never run both stacks against one household. To downgrade the
whole contract, restore a pre-upgrade backup with matching Core, Adapters, and
web versions, or use an explicitly reviewed migration. There is no automatic
kind erasure or support merging to make old metadata valid.

Generic retained rows from Goose 36 remain unclassified until the Adapter
re-registers explicitly. Fixed types derive their kinds from the current schema
catalog without rewriting retained support or State. After a generic field
acquires a kind, a later registration that omits or changes the kind fails.
Preserve the declaration in a rollback binary, or restore a pre-upgrade backup
with matching versions.
