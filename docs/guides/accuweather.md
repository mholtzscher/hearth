# AccuWeather allergy Adapter

`hearth-adapter-accuweather` publishes today's AccuWeather pollen, mold and
air-quality levels for one configured location, and an allergy outlook for the
next days. It runs separately from Core and uses the public
Hearth Adapter SDK.

The levels are AccuWeather's daily forecast categories, not local measurements.
For weather conditions, use the [Pirate Weather Adapter](pirateweather.md) or
your own station.

## Configure and run

1. Create an AccuWeather developer account and subscribe to a Core Weather plan
   at [AccuWeather Developer](https://developer.accuweather.com/). The Adapter
   reads the 5-day daily forecast with `details=true`, which AccuWeather lists in
   the Starter plan. It does not use the Indices API. If your plan omits forecast
   details, health reports `allergy_data_missing`.
2. Copy `configs/accuweather.example.yaml` to a private configuration file.
   Replace the example coordinates. Set `nats_url` to your trusted Hearth NATS
   endpoint and choose a unique stable `adapter_id`.
3. Supply the API key in `HEARTH_ACCUWEATHER_API_KEY` through your
   supervisor or secret manager. Do not put it in YAML, shell arguments, or source
   control.
4. Start the companion while Core is running:

```sh
go run ./cmd/hearth-adapter-accuweather --config /path/to/accuweather.yaml --log-format json
```

The release image is `ghcr.io/mholtzscher/hearth/hearth-adapter-accuweather`.
Mount the configuration read-only and set the key variable on the container. The companion needs outbound
HTTPS to `dataservice.accuweather.com` and access to the configured NATS server.
It has no database, local cache, or inbound HTTP server.

Configuration fields are:

| Field | Requirement |
| --- | --- |
| `adapter_id` | Stable subject-safe slug; one active process per ID |
| `nats_url` | NATS URL; CLI default is `nats://127.0.0.1:4222` |
| `location.name` | Trimmed display name, 1–128 characters; becomes the Device name |
| `location.latitude` | Required finite number between -90 and 90; zero is valid |
| `location.longitude` | Required finite number between -180 and 180; zero is valid |
| `poll_interval` | Go duration, default `1h`, range `15m`–`24h` |

Restart to apply configuration or credential changes. The CLI also accepts
`--adapter-id`, `--nats-url`, `--log-level`, and `--log-format`. Environment sources
use `HEARTH_ADAPTER_ACCUWEATHER_` followed by `CONFIG`, `ADAPTER_ID`, `NATS_URL`,
`LOG_LEVEL`, or `LOG_FORMAT`.

The companion reads `HEARTH_ACCUWEATHER_API_KEY` once at startup. The
value must be nonempty single-line text of at most 4096 bytes after trimming. It
has no YAML field or CLI option, and startup errors name the variable without its
value.

The companion converts the coordinates to an AccuWeather location key with one
geoposition search on its first request, then reuses it until restart. The stable
Binding key is `location`, so renaming the location or correcting its coordinates
preserves canonical IDs and Entity enablement. For a different meaningful
location, use a different Adapter ID so histories do not mix.

## Entities

One virtual Device of kind `sensor` contains a level Entity for each item, a
count Entity for each pollen and mold item, and an outlook Entity for every
forecast day (see [Allergy outlook](#allergy-outlook)):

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
[scale](../../sdk/entitytypes/README.md#scales) that names every level, so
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
the level and count Entities.
Observations carry the response receive time and no source time, because
AccuWeather gives no forecast issue time. Equal levels still produce new
Observation evidence. A missing, non-integer or out-of-range level, or a
response with no day for today, publishes nothing for that item and reports all
of its Entities unavailable with `level_unavailable`. A valid level with a
missing, negative or non-integer count reports only the count unavailable. Core
retains the last State, and a missing value never becomes zero. With no day for
today, the outlook is still published, starting at the first later day. There
are no Commands.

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

Your plan's quota must cover the location lookup at each start and the scheduled
polls. The levels are daily forecasts, so the hourly default is enough. It uses
about 750 calls a month, and the Starter plan allows 15,000. There is no
automatic retry.

Each HTTP attempt has a 10-second deadline and a 1 MiB response limit. Requests send the key in the `Authorization: Bearer` header, never in
the URL. Redirects are refused.

HTTP 429 starts a cooldown before the next poll. It honors a bounded
`Retry-After`; otherwise it lasts one poll interval.

| Evidence | Meaning and action |
| --- | --- |
| `provider_authentication` | Check `HEARTH_ACCUWEATHER_API_KEY` and that your plan includes daily forecasts; restart after key changes |
| `provider_throttled` | Wait for the cooldown or quota reset |
| `provider_unavailable` | Network failure, timeout, or any other non-success status; later polls can recover |
| `invalid_response` | Malformed, oversized, or out-of-order data, or an unusable location key |
| `allergy_data_missing` | The forecast has no pollen or air-quality levels on any day; check that your plan returns forecast details |
| `level_unavailable` | Today's level for one item is missing or invalid; its last State remains readable. The outlook omits that item for that day. |

Polls establish Adapter health and Entity availability. A failed poll publishes
nothing, so the outlook and level Entities keep their last State. Shutdown cancels
outstanding provider reads, joins polling, then releases the Session. No pending
poll is replayed. The companion registers no Adapter Functions.

## Verification

Unit tests cover decoding, today selection, partial data, polling, throttling, and
the outlook. Synthetic HTTP integration tests cover transport behavior. The
production-Core journey checks registration, retained State, the outlook, and
unavailable items through public boundaries:

```sh
GO_PACKAGES='./internal/adapters/accuweather ./internal/app/accuweather ./cmd/hearth-adapter-accuweather' mise run test -- -tags=integration,e2e
```

The tests use synthetic responses shaped like AccuWeather's documented ones, so
they do not establish live compatibility. For a live smoke
test, set an authorized key and location, start the companion, read its
Entities through `/v1/entities`, and compare today's levels and the outlook with
AccuWeather's website for the same location.
