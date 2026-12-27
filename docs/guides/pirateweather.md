# Pirate Weather Adapter

The `hearthd` daemon includes the Pirate Weather Adapter. Add a
`pirateweather` entry under `adapters`; the daemon runs the Adapter worker
in-process alongside Core and any other configured Adapters. It publishes modeled
current conditions and hourly and daily forecasts for one configured location,
and exposes fresh forecasts on demand as Adapter Functions.

Pirate Weather is a modeled weather source, not your Ecowitt station. Keep its
Device and Entities separate from station measurements. Forecast Functions never
publish Entity State; the polled forecast Entities do.

## Configure and run

1. Subscribe to the forecast API at [Pirate Weather](https://pirateweather.net/).
   A new subscription may take up to 20 minutes to activate.
2. Store the API key in a private regular file readable by the daemon process, at
   most 4096 bytes with nonempty single-line text after trimming, or name an
   environment variable holding the key in `api_key_env`. Specify exactly one of
   `api_key_file` or `api_key_env`; both or neither fails startup. Do not put the
   key value in YAML, shell arguments, source control, or Function arguments.
3. Copy [the config example](../../configs/pirateweather.example.yaml) to a
   private daemon configuration file, such as `configs/pirateweather.yaml`, or
   copy its `adapters` entry into your existing `configs/hearthd.yaml`.
   Replace the example location display name and coordinates. Adapter entries
   and `settings` are YAML-only. Household settings resolve from CLI flags,
   `HEARTHD_` environment variables, YAML, then defaults; an explicit
   `--config` path must exist.
4. Supply the household Agent provider credential through your supervisor or
   secret manager. The example selects OpenAI and needs
   `HEARTH_OPENAI_API_KEY`. Keep Agent keys out of YAML and command arguments.
5. Build and start the daemon from the repository root:

   ```sh
   mise run blood-build
   .data/blood-hearthd/bin/hearthd --config configs/pirateweather.yaml --create
   ```

   Use `--create` only when `sqlite_path` does not exist yet; omit it on every
   later start. Run the daemon in the foreground under your supervisor. SIGINT
   or SIGTERM cancels provider reads, joins Adapter workers, and closes SQLite.
   Restart the daemon to apply configuration or credential changes. A failed or
   stalled Adapter worker is fenced offline and requires a daemon restart.

The Adapter needs outbound HTTPS to `api.pirateweather.net`. It has no
database of its own, local cache, inbound HTTP server, or Home Assistant
dependency. There are no Adapter-specific CLI flags or environment overrides
beyond the named `api_key_env` variable.

Configuration fields are:

| Field | Requirement |
| --- | --- |
| `kind` | Literal `pirateweather` |
| `adapter_id` | Stable subject-safe slug; unique among configured Adapters |
| `settings.api_key_file` or `settings.api_key_env` | Exactly one secret reference; private regular file or environment variable name |
| `settings.location.name` | Trimmed display name, 1–128 characters |
| `settings.location.latitude` | Required finite number between -90 and 90; zero is valid |
| `settings.location.longitude` | Required finite number between -180 and 180; zero is valid |
| `settings.poll_interval` | Duration, default `15m`, range `15m`–`24h` |

The Adapter reads the key at startup. The stable Binding key is `location`.
Renaming the location or correcting its coordinates preserves canonical IDs and
Entity enablement. For a different meaningful location, use a different Adapter
ID so histories do not mix.

## Current-condition Entities

One virtual Device of kind `sensor` contains these read-only Entities:

| Entity key | Canonical unit |
| --- | --- |
| `temperature`, `apparent-temperature` | Integer milli-Celsius |
| `relative-humidity` | Percent |
| `pressure` | hPa, sea-level pressure |
| `wind-speed`, `wind-gust` | m/s |
| `wind-direction` | Degrees |
| `precipitation-rate` | mm/h, liquid-water equivalent, not snow depth |
| `precipitation-probability`, `cloud-cover` | Percent |
| `uv-index` | Index |

The Adapter requests SI data; household presentation converts canonical values
for display. Existing numeric cards, State history, and automations can use the
Entities. There are no Commands.

## Forecast Entities

The same Device also contains two read-only forecast Entities:

| Entity key | Entity type | State |
| --- | --- | --- |
| `hourly-forecast` | `hearth.hourlyforecast/v1` | Up to 48 hourly periods, starting with the provider's current hour |
| `daily-forecast` | `hearth.dailyforecast/v1` | Up to 8 daily periods, starting with today at the location |

Each canonical State is one forecast snapshot, `{"periods": [...]}`, and the newest
snapshot replaces the previous one. Period fields match the Function results
below, with two differences: the provider `icon` becomes the Hearth `condition`
(`clear-day`, `clear-night`, `partly-cloudy-day`, `partly-cloudy-night`,
`cloudy`, `rain`, `snow`, `sleet`, `thunderstorm`, `wind`, or `fog`; any other
icon omits it), and State has no `icon`, `precipitation_type`, location name,
retrieval time, or timezone. An empty provider summary is omitted. The Forecast
dashboard card reads these Entities; see [Dashboards](../reference/dashboards.md).

Entity-detail reads return both `state.canonical` and `state.display` forecast
trees. Each uses the same unit-neutral period fields, such as `temperature`,
with inline values and units. Collections, embedded Device Entities, and MCP
retain single-representation reads and their canonical selector. Ingestion,
retained State, raw audit, and Function results remain canonical. See
[forecast read representations](../reference/units.md#forecast-snapshots).

Forecast Observations carry the response receive time and no source time: the
provider gives no forecast issue time, and `currently.time` describes current
conditions. A missing or invalid `hourly` or `daily` block publishes nothing for
that Entity and reports it unavailable with `forecast_unavailable`; its last
forecast remains, and current conditions and Adapter health are unaffected.

Forecast Entities have no scalar State fields, so they have no numeric history
charts, State change history, or automation triggers. A disabled Entity stays
disabled across restart; the Adapter reports availability but skips Observation
reports for Entities that registered disabled, and it never changes enablement.

Every forecast Observation is retained under Core's ordinary Observation history
policy. Storage depends on payloads, the configured polling interval, and the
[history retention configuration](../../configs/hearthd.example.yaml). A full
48-hour and 8-day forecast is tens of kilobytes of Observation JSON per poll:
at the 15-minute default the two forecast Entities can accumulate tens of
megabytes over a 30-day retention window before database row and index overhead.
Increase `poll_interval` or shorten `observation_retention` if storage matters.

## Polling

The first poll runs immediately after registration. Later polls wait one interval
after the preceding poll completes, with no overlapping polls or catch-up work.
Each poll is one provider request for the `currently`, `hourly`, and `daily`
blocks.

Equal readings still produce new Observation evidence. Missing, null, sentinel,
wrong-type, or out-of-range values do not become zero; their Entities become
unavailable while Core retains last State. Valid sibling values still publish.
If no current-condition reading is usable, the poll fails with
`invalid_response` instead.

Provider `currently.time` is the conditions-valid time, not the model ingestion
time. It appears in `source_updated_at` with that limitation. The Adapter
rejects a current response more than two poll intervals old or more than one
minute in the future. Successful publication means Core committed the new
evidence; it does not prove the modeled conditions or physical truth.

## Query hourly and daily forecasts

Discover the Functions through the existing HTTP or MCP interface. The agent can
use `list_adapter_functions`, `get_adapter_function`, and
`invoke_adapter_function`.

| Function | Required arguments | Result |
| --- | --- | --- |
| `get_hourly_forecast` | `{"hours":24}`, integer 1–48 | Up to that many hourly periods, starting with the provider's current hour |
| `get_daily_forecast` | `{"days":8}`, integer 1–8 | Up to that many daily periods, starting with today |

Every successful invocation uses a fresh API response, not a local forecast
cache. Function requests share the provider cooldown and can run concurrently
with periodic polling; a Function never publishes Entity State. Shorter provider
horizons remain shorter. Results contain `location_name`, `retrieved_at`, an
IANA `timezone`, and `periods`. Period timestamps are UTC; daily `date` is
local to the returned timezone. Unit-neutral measurement fields include
`temperature` (degrees Celsius), `humidity` (percent, 0–100), and
`wind_speed` (m/s). The published output schema documents each canonical unit;
Function results do not use household projection. Optional missing measurements
and text are omitted. A malformed or empty requested block fails instead of
returning an empty successful forecast.

Daily `temperature_min` and `temperature_max` describe midnight-to-midnight
extremes, not the daytime high and overnight low. Daily precipitation probability is the
provider's maximum; today's value may concern only the remaining hours. A
precipitation rate is liquid-water equivalent, not accumulated depth. Function
results keep the provider's summary and icon text unchanged.

```sh
CORE=http://127.0.0.1:8080
ADAPTER=pirateweather-home
FUNCTION=get_hourly_forecast
curl -fsS "$CORE/v1/adapters/$ADAPTER/functions"
REVISION=$(curl -fsS "$CORE/v1/adapters/$ADAPTER/functions/$FUNCTION" | jq -er .catalog_revision)
jq -n --arg revision "$REVISION" \
  '{catalog_revision:$revision,arguments:{hours:24}}' |
  curl --fail-with-body -X POST \
    "$CORE/v1/adapters/$ADAPTER/functions/$FUNCTION/invocations" \
    -H 'Content-Type: application/json' --data-binary @-
```

Inspect the returned `status` and retained invocation ID, not just HTTP 200. Core
retains successful results under its ordinary Function-history policy. Rediscover
the catalog after a daemon restart. See [Adapter Functions](../reference/adapter-functions.md).

## Quota and failure recovery

Your subscription quota must cover scheduled polling, forecast invocations, and
startup polls.
The provider recommends no faster than 15 minutes. This Adapter has no automatic
forecast retry or response cache; repeated agent questions make additional calls.

Each HTTP attempt has a 10-second deadline and a 1 MiB response limit. The
Function deadline is 15 seconds and the encoded result limit is 64 KiB. Oversized
or invalid results fail safely rather than returning partial JSON. Requests use
the `Apikey` header, not a secret in the URL. Redirects are refused.

HTTP 429 starts a shared cooldown for polls and Functions. It honors `Retry-After`
and, when remaining quota is explicitly zero, `Ratelimit-Reset` seconds until
reset, choosing the later valid time. Without usable bounded timing evidence,
cooldown lasts one poll interval. Requests already in progress may finish.

Health and availability reason codes use the prefix
`adapter.hearth-adapter-pirateweather.`; the table lists their suffixes.

| Evidence | Meaning and action |
| --- | --- |
| `provider_authentication` | Check subscription activation and the configured key; restart after key changes |
| `provider_throttled` | Wait for cooldown/quota reset; do not repeatedly invoke forecasts |
| `provider_unavailable` | Network, timeout, or provider refusal; later polls/calls can recover |
| `invalid_response` | Wrong units, malformed/oversized data, stale or unusable current conditions, or an unusable requested block |
| `measurement_unavailable` | A current measurement is missing or invalid; last State remains readable |
| `forecast_unavailable` | The poll's hourly or daily block is missing or invalid; the last forecast remains readable |

Polls alone establish Adapter health and Entity availability. A failed forecast
Function does not rewrite the previous current-condition evidence; the next poll
reassesses upstream health. Recovery reports fresh availability after healthy
evidence is acknowledged. A disabled Entity stays disabled across restart; the
Adapter reports availability but skips Observation reports for Entities that
registered disabled, and it never changes user enablement.

Shutdown cancels outstanding provider reads, joins active Functions and polling,
and then the daemon fences the Adapter generation. No pending forecast or poll is
replayed on restart.

## Verification

Unit tests in `blood/adapters/pirateweather/src` cover conversions, partial
data, forecast publication, bounded polling, cooldown, provider errors, stable
location identity, Function concurrency, and cancellation. Synthetic HTTPS
journeys exercise transport behavior. The isolated public journey
(`scripts/blood-journey --case pirate`) checks registration, retained current
and forecast State, fresh Function results, retained invocation evidence, and
clean shutdown through public boundaries.

Synthetic tests do not establish live Pirate Weather compatibility. For a live
smoke test, supply an authorized key and location in the daemon configuration,
start `hearthd`, read its Device and Entities through `/v1/devices` and
`/v1/entities`, including both forecast States after the first poll, invoke both
Functions, and inspect `/v1/adapter-function-invocations/<id>` for the retained
result. Confirm units, timestamps, and availability before relying on it for
household automations.
