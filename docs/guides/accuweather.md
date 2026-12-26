# AccuWeather allergy Adapter

The `hearthd` daemon includes the AccuWeather Adapter. Add an `accuweather`
entry under `adapters`; the daemon runs the Adapter worker in-process alongside
Core and any other configured Adapters. It publishes today's AccuWeather pollen,
mold and air-quality levels for one configured location, and an allergy outlook
for the next days.

The levels are AccuWeather's daily forecast categories, not local measurements.
For weather conditions, use the [Pirate Weather Adapter](pirateweather.md) or
your own station.

## Configure and run

1. Create an AccuWeather developer account and subscribe to a Core Weather plan
   at [AccuWeather Developer](https://developer.accuweather.com/). The Adapter
   reads the 5-day daily forecast with `details=true`, which AccuWeather lists in
   the Starter plan. It does not use the Indices API. If your plan omits forecast
   details, health reports `allergy_data_missing`.
2. Copy [the config example](../../configs/accuweather.example.yaml) to a private
   daemon configuration file, such as `configs/accuweather.yaml`, or copy its
   `adapters` entry into your existing `configs/hearthd.yaml`. Replace the
   example location display name and coordinates. Adapter entries and
   `settings` are YAML-only. Household settings resolve from CLI flags,
   `HEARTHD_` environment variables, YAML, then defaults; an explicit
   `--config` path must exist.
3. Supply the API key through exactly one of `settings.api_key_env` or
   `settings.api_key_file`. `api_key_env` names an environment variable, such
   as the example's `HOME_WEATHER_KEY`. `api_key_file` names a private
   regular file, at most 4096 bytes, with nonempty single-line text after
   trimming. Use your supervisor or secret manager. Do not put the key value in
   YAML, shell arguments, or source control. A missing, ambiguous, empty, or
   malformed key reference fails startup before any Adapter worker starts.
4. Supply the household Agent provider credential through your supervisor or
   secret manager. The example selects OpenAI and needs
   `HEARTH_OPENAI_API_KEY`. Keep Agent keys out of YAML and command arguments.
5. Build and start the daemon from the repository root:

   ```sh
   mise run blood-build
   .data/blood-hearthd/bin/hearthd --config configs/accuweather.yaml --create
   ```

   Use `--create` only when `sqlite_path` does not exist yet; omit it on every
   later start. Run the daemon in the foreground under your supervisor. SIGINT
   or SIGTERM cancels provider reads, joins Adapter workers, and closes SQLite.
   Restart the daemon to apply configuration or credential changes. A failed or
   stalled Adapter worker is fenced offline and requires a daemon restart.

The Adapter needs outbound HTTPS to `dataservice.accuweather.com`. It has no
database of its own and no inbound HTTP server. It registers no Functions,
Commands, or notification destinations.

Configuration fields are:

| Field | Requirement |
| --- | --- |
| `kind` | Literal `accuweather` |
| `adapter_id` | Stable subject-safe slug; unique among configured Adapters |
| `settings.api_key_env` or `settings.api_key_file` | Exactly one secret reference; environment variable name or private regular file |
| `settings.location.name` | Trimmed display name, 1–128 characters; becomes the Device name |
| `settings.location.latitude` | Required finite number between -90 and 90; zero is valid |
| `settings.location.longitude` | Required finite number between -180 and 180; zero is valid |
| `settings.poll_interval` | Duration, default `1h`, range `15m`–`24h` |

The Adapter reads the selected key at startup. Startup diagnostics never print
the key value. There are no Adapter-specific CLI flags or environment overrides.

The Adapter converts the coordinates to an AccuWeather location key with one
geoposition search on its first request after startup, then reuses it until
restart. The stable Binding key is `location`, so renaming the location or
correcting its coordinates preserves canonical IDs and Entity enablement. For a
different meaningful location, use a different Adapter ID so histories do not
mix.

## Entities

One Device of kind `sensor` contains a level Entity for each item, a count Entity
for each pollen and mold item, and one allergy-outlook Entity holding up to five
daily periods (see [Allergy outlook](#allergy-outlook)):

| Item | Level (`numericsensor/v1`) | Count (`numericsensor/v1`) |
| --- | --- | --- |
| Tree pollen | `tree-pollen-level`, 1–5 | `tree-pollen-count` |
| Grass pollen | `grass-pollen-level`, 1–5 | `grass-pollen-count` |
| Ragweed pollen | `ragweed-pollen-level`, 1–5 | `ragweed-pollen-count` |
| Mold | `mold-level`, 1–5 | `mold-count` |
| Air quality | `air-quality-level`, 1–6 | None |

A level is AccuWeather's `CategoryValue`; higher is worse. Every level uses
quantity kind `category_level` with unit `1`, so it displays as a whole number
and charts and compares as a plain number in dashboards, history and Automation
conditions, such as "tree pollen level is at least 4".

Each level's support declares a category
[scale](../reference/units.md#read-representations) that names every level, so
dashboards and the agent show words rather than a bare number:

| Level | Pollen and mold | Air quality |
| --- | --- | --- |
| 1 | Low | Good |
| 2 | Moderate | Moderate |
| 3 | High | Unhealthy for sensitive groups |
| 4 | Very high | Unhealthy |
| 5 | Extreme | Very unhealthy |
| 6 | | Hazardous |

The words are Hearth's, in English, whatever language AccuWeather answers in.
Level 1 has normal concern, levels 2 and 3 elevated, and level 4 and above
high.

A count is AccuWeather's raw `Value`: pollen grains or mold spores per cubic
metre of air, as a whole number from 0 to 1,000,000. Counts use quantity kind
`allergen_concentration` with unit `/m³` and display as whole numbers, so you can
chart them or set your own thresholds, such as "ragweed count above 50". For air
quality, `Value` is an index rather than a count and is not published.

AccuWeather does not cover every region. Outside its pollen coverage, such as
Sydney, it reports every item as `Low` with a raw value of `0` on every day, and
the Adapter publishes that as level 1 and count 0. This looks the same as a genuinely low
day, so compare a few days with AccuWeather's website for your location before
relying on the levels.

Each poll takes the forecast day whose local date at the location is today for
the level and count Entities. Observations carry the response receive time and
no source time, because AccuWeather gives no forecast issue time. Equal levels
still produce new Observation evidence. A missing, non-integer, or out-of-range
today's level publishes nothing for that item and reports its Entities
unavailable with `level_unavailable`. A valid level with a missing, negative,
non-integer, or over-range count reports only the count unavailable with
`level_unavailable`.
Core retains the last State, and a missing value never becomes zero. With only
later forecast days, today's Entities are unavailable and the outlook still
publishes, starting at the first later day. If the response has no forecast day
from today onward, the poll fails with `invalid_response`. There are no
Commands. A disabled Entity stays disabled across restart; the Adapter reports
availability but skips Observation reports for Entities that registered
disabled.

## Allergy outlook

`allergy-outlook` (**Allergy Outlook**) is a `hearth.dailyoutlook/v1` Entity
holding every day AccuWeather forecasts from today, up to five. Each poll
publishes it from the same forecast response as today's levels, so it costs no
extra provider calls. Its support declares one series per item, in the order
`tree_pollen`, `grass_pollen`, `ragweed_pollen`, `mold`, and `air_quality`, with
the same 1–5 or 1–6 scale as the item's level Entity. Pollen and mold series also
declare a `Count` detail in `/m³`.

```json
{"periods": [
  {"date": "2026-05-01",
   "values": {"tree_pollen": 4, "grass_pollen": 1, "ragweed_pollen": 1, "mold": 2, "air_quality": 1},
   "details": {"tree_pollen": 120, "grass_pollen": 3, "ragweed_pollen": 0, "mold": 250}},
  {"date": "2026-05-02", "values": {"tree_pollen": 3}}
]}
```

`date` is the local calendar date at the location. A missing or invalid level is
absent from `values`, and a missing or invalid count is absent from `details`;
neither becomes zero. A day with no valid item stays in the outlook with empty
`values`. Each value's quantity metadata carries its series scale, which names
the bands; see [Daily outlooks](../reference/units.md#daily-outlooks). The agent reads the
outlook with `get_entity`.

## Quota and failure recovery

Your plan's quota must cover the location lookup at each daemon start and the
scheduled polls. The levels are daily forecasts, so the hourly default is enough.
It uses about 750 calls a month, and the Starter plan allows 15,000. There is no
automatic retry.

Each HTTP attempt has a 10-second deadline and a 1 MiB response limit. Requests send the key in the `Authorization: Bearer` header, never in
the URL. Redirects are refused.

HTTP 429 starts a cooldown before the next poll. It honors a bounded
`Retry-After`; otherwise it lasts one poll interval. A shorter `Retry-After`
never schedules an extra poll.

Health and availability reason codes use the prefix
`adapter.hearth-adapter-accuweather.`; the table lists their suffixes.

| Evidence | Meaning and action |
| --- | --- |
| `provider_authentication` | Check the configured API key and that your plan includes daily forecasts; restart after key changes |
| `provider_throttled` | Wait for the cooldown or quota reset |
| `provider_unavailable` | Network failure, timeout, or any other non-success status; later polls can recover |
| `invalid_response` | Malformed, oversized, or out-of-order data, no forecast day from today onward, or an unusable location key |
| `allergy_data_missing` | The forecast has no pollen or air-quality levels on any day; check that your plan returns forecast details |
| `level_unavailable` | Today's level or count for one item is missing or invalid; its last State remains readable. The outlook omits the invalid level or count for that day. |

Polls establish Adapter health and Entity availability. A failed poll publishes
nothing, so the outlook and level Entities keep their last State. Shutdown
cancels outstanding provider reads, joins polling, and then the daemon fences
the Adapter generation. No pending poll is replayed. The Adapter registers no
Adapter Functions.

## Verification

Unit tests in `blood/adapters/accuweather/src` cover decoding, today selection,
partial data, missing-item availability, polling, throttling, and the outlook.
The default public household journey (`mise run blood-journey-public`,
implemented by `blood/tests/household.py`) exercises AccuWeather registration,
separate locations, retained State across restart, and the Automation and
notification path through public boundaries.

The tests use synthetic responses shaped like AccuWeather's documented ones, so
they do not establish live compatibility. For a live smoke
test, set an authorized key and location in the daemon configuration, start
`hearthd`, read its Entities through `/v1/entities`, and compare today's levels
and the outlook with AccuWeather's website for the same location.
