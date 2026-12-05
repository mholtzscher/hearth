# Agent-first dashboards

Home is a conversation workspace with a live canvas. Ask Hearth for a temperature
view, open it, adjust it, then explicitly save it. Dashboards reopen independently
of their originating conversation. Development tools retain their existing URLs
under secondary navigation.

Without an open view, the conversation fills Home as a single column. Each view
Hearth presents renders live inside its reply; a card loads readings only while
it is on screen. Presenting a view does not open the canvas. **Open in canvas**
shows it beside the conversation for editing, asking Hearth to change it, and
saving; that card then stays compact so the view is not drawn twice. While a
view is open, Hearth's revisions to it update the canvas. Closing a draft with
unsaved changes asks first, except an unedited generated view without a saved
base, which remains recoverable from its conversation. Recent conversations live
in the sidebar, or in a drawer on narrow screens.

The conversation uses assistant-ui's external-store runtime while Hearth owns
HTTP/SSE and retained history. Native composer and suggestion primitives handle
draft text and sending. Replies use native tool-call parts and `GroupedParts`,
with no browser-side tool execution. Missing results remain pending or unknown
rather than becoming completed calls when history is loaded.

`ConversationsProvider` owns each browser conversation's history, active request,
and recovery state. A new conversation gets its URL and Recent entry as soon as
Core creates it. You can open another conversation, start a new one, or visit
Dashboards and Development while a reply runs. Returning shows its live activity
or completed reply. Background views remain in their conversation and do not
replace the currently displayed canvas. Unsaved-view confirmations still apply.
Closing or reloading the tab, or changing the Core connection, cancels the
browser's requests; turns are not detached server jobs.

If a delayed creation returns an ID that already has an open session, that
session remains the owner. The submitted prompt waits for its current request
to finish. A history-recovery failure preserves the waiting prompt for retry
instead of sending it against unreconciled history. If the earlier message
fails, retry or explicitly discard its prompt before sending the queued message.
Successful sessions release their cached history after the last page
unsubscribes; active work and errors remain available until completion or recovery.

Assistant text renders as Markdown (including tables and fenced code), with raw
HTML skipped. **Copy** copies the original reply text rather than tool results
or rendered markup. **Jump to latest** appears when the message viewport is
scrolled away from the bottom. These controls do not save dashboards or send
household Commands.

## Drafts and saves

The Agent's native `compose_view` tool returns an immutable `hearth.view`
artifact. Its successful tool-result commit retains it in conversation history.
History also retains artifacts from legacy `present_view` calls. Neither tool is
available through external MCP. Presentation never saves a dashboard. Invalid
compositions or edits return `invalid_definition`; invalid argument shapes return
`invalid_arguments` with safe diagnostics for every problem, up to eight (see
[MCP errors](mcp-errors.md)). In the tool's input, a card bound to one Entity
names it `entity_id`, list cards name theirs in `series` or `rows`, and every
Entity is a bare ID string; Hearth maps them to the portable slots below. The dashboards HTTP API keeps its
fixed `invalid dashboard input` detail.

Manual edits and agent revisions change a browser draft. **Save dashboard**
creates an independent record; **Save changes** replaces the selected saved base
at its expected revision; **Save as new** creates another record. A conflict
keeps the draft and offers reload or save-as-new. Refreshing or opening a view
does not change its saved revision or execute device Commands.

The selected draft accompanies customization as user context. The browser owns
the base dashboard ID/revision; model output cannot redirect a save. Unsaved
manual edits are session state. Original generated artifacts remain recoverable
while their conversation is retained.

With a selected draft, Hearth can change its title, a Forecast card's period
count, or the window of a TimeSeries, TimeInRange, or Ranking card. A TimeSeries
that compares with the usual range keeps its 24-hour window. Other changes use
**Edit**. To create a
separate view, send a turn without the selected draft. A rejected edit leaves
the draft unchanged.

## Live readings and history

Definitions store canonical Entity references, never captured readings. Visible
views share a connection-scoped request cache. Current State refreshes every ten
seconds; charts refresh at UTC minute boundaries. Focus and restored connectivity
refresh immediately, hidden pages pause timers, and unused subscriptions stop.

State schemas derive selectable scalar fields, including numeric fields inside
objects. The optional binding `field` is a JSON Pointer; omission and `""` select
the root. The asserted `entity_type` must match the actual Entity. Numeric fields
use the schema's `hearth` unit annotation, or dimensionless `1` by default.
Dynamic units reference support and cannot change on re-registration. Cards never
store a display unit. Core projects readings according to the household's
`household_unit_system` (`metric` or `us`) and supplies units, labels, and
precision beside inline numeric values in paired detail and history reads.
Detail reads also carry declared bounds; history reads do not. The
web displays those numbers without converting them again or waiting for a
separate household-settings read. US precipitation is shown in inches or
inches per hour. Formula and control consumers select the same response's
`canonical` values; raw observation audit remains canonical. Current State and
historical Observations are distinct. History uses one-minute rollups through
the Entity history query: 1h has 60 one-minute buckets, 6h has 360 one-minute
buckets, 24h has 288 five-minute buckets, and 7d has 336 thirty-minute buckets.
Ranges start on the bucket grid and end at the requested instant. The final
minute is included whole, so reports after that instant but within its minute
can count in the last bucket. Min/max and arithmetic sample means include
both applied and unchanged values. Optional fields request `nulls:"gap"`: any reported absent selected value
makes all numeric metrics null for that bucket. Empty buckets are also gaps.
Later malformed values still fail the query; missing values are never averaged
away. No seed or inferred interval fills a gap. Pruned observations are not
reconstructed, and current State is never inserted into history. Sample means
are neither time-weighted nor circular means (including hue).

One chart shares a type, field, window and resolved canonical unit. Series whose
delivered unit codes differ are not plotted together, even when
their canonical units match; the incompatible series reports an error.
Brightness State and Commands use integer percentages from 0–100; cards display the actual
normalized observations without device-specific scaling. Adapters round Commands
to native levels, and Core satisfaction allows a one-percentage-point difference.
Hue/saturation share one current Entity read but use distinct history requests.
Color temperature stays in mireds; xy values display as four-decimal fractions.
Inactive color modes do not hide their numeric values.

Yes/no and text fields have their own history: Core records each change of
those fields, and `POST /v1/entities/{entity_id}/state/changes` returns them (see
[State changes](state-changes.md)). StateTimeline rows read a `timeline` over the
card's window and derive their totals in the browser: time per value, and changes
into a value counted only from a known earlier value. WeekPattern reads a
`summary` with one-hour buckets from local midnight six days ago. Both refresh at
UTC minute boundaries like charts. A changed field's interval starts at the
change's `observed_at`; dashed spans have no earlier record. A refused range
(`query_limit`) shows "Too many readings for this window. Choose a shorter one."
on its row while other rows still render.

An absent optional field shows **No value**, not zero or **Never observed**.
Availability, enablement, missing Entities, never-observed State, and request
failure are separate conditions. An old observation alone does not imply an
unavailable Entity. Failed refreshes preserve the last reading with a visible
failure indicator and observation time. Entity links in **Source** close the
details before navigating, so the dashboard's unsaved-changes dialog stays
usable.

## Ownership and extension

The [dashboard module](../../internal/modules/dashboards) owns saved definitions,
validation, and bindings. The [view schemas](../../contracts/views/v1) and
[generated State field catalog](../../contracts/state-fields/v1) define portable
cards and selectable fields. The [browser views feature](../../web/src/features/views)
owns rendering and interaction.

To add a visual form, add its schema, binding declaration, component and editor
under `cards/`, then register it in the catalog and renderer. Add a server binding
extractor if it declares reads. Run `mise run generate` and update shared examples.

To expose a scalar field, declare it in the State schema; numeric fields are
automatically eligible. Add a `hearth` annotation when the field has a unit,
then run `mise run generate`; no dashboard allowlist changes.
See [State annotations](../../entitytypes/README.md) for supported schema forms.
Boolean/string fields use State cards or ReadingList rows. State accepts optional
`words:{true,false}` for booleans only. Without custom words power and binary
sensors read On/Off; `/active` flags read Active/Inactive. Color modes use readable
names; other choices retain their text. A ReadingList has a title and 1–12 rows,
each with a State source, optional label, and optional boolean words. Its footer
states the oldest displayed reading; statuses attach to individual rows.

StateTimeline has a title, a `style`, a `window` (`1h`, `6h`, `24h` or `7d`), and
1–12 rows of yes/no or text fields with optional labels and boolean words. Each
Entity field appears once. `lanes` puts every row on one time axis in its chart
series color, with the current value and totals beside it; `ledger` leads each
row with its current value, a "since" time and totals above a neutral strip;
`feed` lists the changes newest first, grouped by part of the day; in text rows a
known absence reads "No value". The "since"
time appears only when the timeline's last value matches current State. The feed
folds more than three changes of one row in one part of the day into one line
with a count and pulse strip, shows 12 entries, and reveals 12 more per
**Show earlier changes**. A card lights its afterglow dot when a history refresh
changes a row's latest value after it held still for two minutes. The dot always
sits just before what it marks: the age, the footer's first item when the card
states no age, or a row's value (see
[DESIGN.md](../../DESIGN.md), Afterglow; the same rule applies to every card).

WeekPattern binds one yes/no field with an optional label and words. It shades 7
local days by 24 hours at five levels (0, 1–5, 6–15, 16–30 and over 30 minutes
true) and states each day's changes into true and time true. Future hours are
outlined; hours without a known value are dashed. Its afterglow dot lights when
a history refresh changes a shaded level or a daily total after all of them have
held still for two minutes. Each one-hour bucket counts toward the local hour it
starts in: a one-hour daylight-saving shift merges or empties one cell, and a
half-hour shift (as on Lord Howe Island) attributes the rest of that week's
hours half an hour late.

TimeSeries charts 1–8 series over one window. Series share one canonical unit;
they may differ in Entity type and field, and one Entity may appear twice with
different fields, so a thermostat's target and room temperature share a chart.
A field that is set, not measured (a numeric setting, brightness, or a
thermostat `/target_*` field), is drawn as a step line with a dot at each
change. History is bucketed, so a change is drawn at the start of the bucket it
happened in. `compare:"typical"` requires exactly one series with window `24h`.
It draws today from local midnight in five-minute buckets over the lowest and
highest of the previous 7 local days' half-hour averages for each time of day,
and states whether today is above, below, or within that range. A time of day
seen on fewer than two earlier days has no range; with none at all the card says
"Not enough history to compare."

Ranking has a title, 2–12 rows of distinct numeric fields in one canonical unit,
and an optional `range` window. It sorts the current readings highest first. It
draws a range plot (a dot on a shared scale, with each row's minimum and maximum
over `range`) when `range` is set, when the quantity kind is temperature,
atmospheric pressure, color temperature, color hue, or chromaticity, or when a
value is negative. Otherwise it draws bars from zero. Rows that deliver
different units show "Readings use incompatible units." instead of a plot.

WeekGrid binds one numeric field with an optional label. It shows 7 local days
by 8 three-hour blocks, each printing the average of its bucket means, and each
day's average. Blocks are placed by their local start time. A block without
samples is dashed and a block still to come is outlined.

TimeInRange binds one numeric field with a `window` and one or two ascending
`thresholds` in the field's canonical unit. It counts the window's buckets whose
mean falls in each range and states each range's hours and share of the buckets
that have samples. One threshold gives "Below T" and "T and above"; two add the
range between them, which includes both ends. Range names use the household
unit, so changing the unit system changes labels and never shares. The Agent
writes thresholds in the household unit it reads, and `compose_view` converts
them to the canonical unit; a definition presented or saved directly is already
canonical. The browser editor enters thresholds in the canonical unit and names
it.

PeriodTotals binds one yes/no field with optional label and words, a `period`,
and a `style`. `day` shows time true for each of the last 7 local days; `hour`
shows each of the last 24 hours. `columns` draws one bar per period and `ledger`
one row per period. The current period is marked "so far", and a period without
history shows "No history", not zero. It reads the same one-hour `summary` as
WeekPattern. Totals of a running counter, such as energy or rain per day, are
not supported.

Metric accepts `trend:"1h"|"6h"|"24h"|"7d"` and `range:true`. Trends reuse the
rollup-backed history query, preserve gaps, and state the sampled range. Range is
available only when the field declares bounds through its `hearth.range`
annotation (literal bounds or required numeric support references). Bounds use
the reading's display unit. A value outside them remains visible and is named
Above/Below the range; the marker pins to the track's endpoint.

Gauge binds one numeric field with an optional label and draws it against the
named bands its Entity declares, such as pollen or mold level, air quality, UV
index, or soil moisture. The field must be one that can declare a scale (today
the root of a `hearth.numericsensor/v1` Entity, through `state.scale`), and the
Entity's support must declare one; the validator rejects the binding otherwise,
and a stored view whose Entity later loses its scale shows the value with "No
scale for this reading". Core resolves the scale into the reading's quantity
metadata, in the household display unit. Every band takes an equal share of the
bar. A category scale marks its whole level; a continuous one interpolates the
value within its band and adds a tick. Each band's concern (neutral, normal,
elevated, high) sets its tone, and band words always carry a dot. Hovering,
tapping, or focusing the bar and pressing the arrow keys names each band, its
extent, and the current value in a tooltip; Escape closes it. Every slot has a
fixed height, so a Gauge's height depends only on its width, and it joins the
160px tile grids with Metric and State. Status words stay on the card's reserved
last line rather than the header.

GaugeList has a title and 2–8 rows of distinct scaled fields, each with an
optional label. It draws each row as a bar of its bands in which every band up
to the current one fills in its own tone, so the longest bar is the worst row.
Rows use two columns from a 460px content width, and each row's status stays on
its own meta line.

Device cards bind `device:{kind:"device",device_id}` and optionally override
their title with `label`. They read the Device's live membership, skipping event
sources and unknown types. Each State-bearing Entity contributes its primary
reading, with qualifiers such as color `active` flags omitted. Numeric settings
show their value or choice according to mode. A Device with exactly one power
and one brightness Entity uses a light composite, retaining per-Entity statuses.
Other readings become rows, at most 12; truncation is stated and Source links
every readable Entity plus Device details. View writes validate Device existence.
The [binding validator](../../internal/modules/dashboards/view_bindings.go) owns the
combined limit on distinct Entity and Device references per view.

ToggleTile binds one `source` with `kind:"entity-state"`,
`entity_type:"hearth.power/v1"`, and its root field. It may override the label.
The entire tile except **Source** is one power control when the Entity supports
`set`; there is no separate toggle. Its On/Off reading, checked state, and faint
violet On surface reflect observed State. Pending and failure lines express
Command intent separately. Unsupported Operations leave the reading read-only;
disabled Entities retain a disabled control, and missing Entities cannot send
Commands.

For a metering plug, optional `metric:{source,window,detail?}` selects one numeric
State field and a `1h`, `6h`, `24h`, or `7d` sparkline. The displayed number and
history always use that same explicit source. `metric.detail:{source,label?}`
adds one independently bound numeric reading, such as a total-energy counter;
it is not calculated from the sparkline. Both numeric sources must belong to
the power Entity's Device, checked on presentation and save. They count toward
the view's reference budget. The editor offers same-Device numeric fields
and preserves an existing selection when discovery fails. A missing or
unavailable selected source never silently switches to another metric. Each
reading keeps its own statuses; the footer states the oldest displayed reading.

ToggleList has a `title` and 1–12 ordered `rows:{source,label?}`. Every row binds
a distinct power Entity's root and derives its switch from current support.
Source choices include the Entity name for multi-endpoint Devices and an ID
when names still collide. Replacing a source resets its row label to identify
the new target; the label remains editable.
Optional `all_off:true` offers **Turn all off**. One gesture requests a separate
`set(false)` Command for each enabled, supported row not already observed Off,
including never-observed and unavailable rows. It skips disabled and read-only
rows. The group action waits while any list Command is pending; individual
controls continue to use the shared queue. Its summary counts currently
observed Off readings and names failures, without claiming atomic execution or
physical outcomes. Each failed row retains its own recovery message.

ToggleTile and ToggleList since lines use the last 24 hours of State changes,
independently of current reads. A matching interval after a known opposite value may name its start;
a seed clamped to the window boundary only establishes **On/Off throughout last
24h**, not an exact change time. Missing, failed, or nonmatching history omits
the since time without preventing power control. A first observation after unknown
coverage does not establish a switch time. No On/Off sparkline is added.

Weather cards bind named slots, each read from an Entity's root. Slots that
accept `hearth.numericsensor/v1` also require its stored unit, checked when a
view is presented or saved: `mm/h` for rain rates, `mm` for rain totals, and
`deg` for wind direction. The editor offers only matching sensors.

- OutsideNow requires an outdoor `temperature` and optionally binds `humidity`,
  `wind`, `wind_direction`, `rain_rate`, and `rain_today`. It reads 24 hours of
  temperature for the sampled high and low. Conditions come from measurements:
  AMS rain intensity from the rate, and wind words from the Beaufort scale. If
  temperature history fails to refresh, a warning appears and retained extrema
  are labelled **Last loaded 24 h**, not the current rolling window. Source
  states the history interval's exact start and end; current readings keep their
  independent observation times.
- Rain requires a `rate` and optionally binds `storm`, `totals` (`day`, `week`,
  `month`, `year`), and a `trend` window for the rate. While the storm total is
  above zero it leads; otherwise the rate does, and a zero rate reads **Dry**.
  Totals are the station's own counters; the card never sums the rate.
- Wind requires `speed` and optionally binds `gust`, `direction`, `max_gust`,
  and a `trend` window for the sustained speed, read from the same speed
  Entity. It names the Beaufort force and draws where the wind comes from on
  a compass. Direction has no history, because history means aren't circular.
- Pressure binds one `hearth.pressure/v1` `source` and an optional `trend`. It
  always reads 6 hours of history to compare the latest minute with the one
  nearest three hours earlier, within ten minutes, and words the change with Met
  Office thresholds. The latest historical sample must also be within ten
  minutes of the current time, checked each minute even if history refreshes
  fail. A failed refresh shows a warning independently of the optional trend;
  expired history shows no tendency while the live pressure reading remains.

Conditions, Beaufort forces, and pressure tendencies use fixed thresholds.
Entity-detail and aggregate-history reads return household values and their
canonical formula inputs together from one Observation or history aggregation.
Both representations share a cache entry. A pending refresh keeps the previous
complete reading, so conditions do not disappear or insert fallback rows between
responses. A failed refresh retains that complete reading with its warning.
Pressure words its tendency from the canonical metrics and states the change
from the household metrics of the same buckets. Rain totals share one unit label
only when every total has that unit. The cards do not show feels-like or dew point.

Each reading keeps its own statuses; the footer states the oldest displayed
reading. Weather cards count toward the reference budget like other cards.

Forecast binds one `source` Entity of type `hearth.hourlyforecast/v1` or
`hearth.dailyforecast/v1` and reads its whole State; there is no `field`. Its
optional `periods` is 6–48 for hourly (default 24) and 3–8 for daily (default
8); the JSON Schema ties the range to the source type, and Core also checks on
present and save that the Entity exists with that type. The title defaults to
**Next 24 hours** or **Next 8 days** from the count. The card shows modeled
forecasts, not station readings:

- Daily lists one row per upcoming day: the day (**Today** first), a condition
  icon, the precipitation chance, the low, a bar spanning the shown days' range,
  and the high.
- Hourly charts upcoming hours: a temperature line with gaps where a period has
  no temperature, precipitation-chance bars, and icons and temperatures every 1,
  2, 3, or 6 hours for up to 6, 12, 24, or 48 hours. Below 22px per hour the plot
  scrolls inside the card.
- Precipitation chance shows only at 10% or more. Core returns forecast values
  in household units with per-period quantity metadata. The card formats those
  values without conversion or a household-settings read; forecast temperature
  metadata recommends whole degrees. The same detail response includes canonical
  values under matching field names; see [forecast read representations](units.md#forecast-snapshots).
- Periods that have ended drop at each minute without a refetch: an hour once it
  is over, a day once the viewer's local date passes it. With none left, the card
  says the last forecast has passed.
- The footer states the forecast's observation time. An unavailable or disabled
  Entity keeps its last forecast, dimmed.

Outlook binds one `source` Entity of type `hearth.dailyoutlook/v1` and reads
its whole State; there is no `field`. Optional `series` lists series keys from
the Entity's support to show, in order (1–8 distinct keys; every series in
support order by default), and optional `periods` is 3–8 upcoming days (every
upcoming day by default). Core checks on present and save that the Entity has
that type and that support declares each key. The title defaults to the
Entity's name. The card shows modeled outlooks, not station readings, as a day
picker:

- A tab per upcoming day carries the day (**Today** first) and, from a 400px
  card, its date. The card opens on today. The arrow keys, Home, and End move
  between days, and selection follows focus. Five days fit a 320px card; days
  that don't fit scroll inside the tab row.
- A thin underline marks a day whose worst band is elevated or high, in that
  band's tone; a day with nothing elevated has none. Each tab's tooltip and
  accessible name say that day's worst series and band, such as "worst: Ragweed
  Pollen, Extreme".
- One muted line names the peak, such as "Peaks Wednesday · Ragweed Pollen
  Extreme". Activating it selects that day. A week with no elevated or high
  day reads "No elevated days", and one where no shown series has a value reads
  "No forecast".
- "Worst" is the highest concern, then the highest share of the way up the
  band's own scale, then the series listed first; across days, the earliest.
  Only the shown series and days count.
- Below the tabs, each shown series has a row for the selected day: its band
  words with a tone dot, a bar that fills every band up to the forecast one
  (with a tick for a continuous value), and its detail, such as a pollen count,
  or else its value. Hovering, tapping, or focusing a row names the band, its
  extent, and the detail; the up and down arrow keys step through the rows.
- A day with no value for a series reads "No forecast". A configured series
  that support no longer declares keeps its row and reads "Not in this
  forecast".
- Core returns each cell in household units with its resolved scale; the card
  formats those values without conversion. Days before the viewer's local date
  drop at each minute without a refetch; with none left, the card says the last
  outlook has passed.
- The footer states the outlook's observation time. An unavailable or disabled
  Entity keeps its last outlook, dimmed. With days to show, the body's height
  depends only on the card's width and its number of series, not on the
  selected day or its words.

AirPurifier binds each purifier role to an explicit Entity's root: `power`
(`hearth.power/v1`) and `pm25` (a numeric sensor in `µg/m³`) are required;
`filter_life` (a numeric sensor in `%`), `mode` and `fan_level`
(`hearth.enumsetting/v1`), `display`, and `child_lock` (`hearth.power/v1`) are
optional. Roles are explicit because Power, Display, and Child lock share one
Entity type, and a card never chooses by name or list order. On presentation
and save, Core checks each role's type and unit, that `mode` has 2–5 choices,
that `fan_level` choices are exactly `1` to `N` with N from 2 to 10, that every
role names a different Entity, and that all of them belong to the power
Entity's Device. A full card uses 7 of the view's 16 references.

- `layout:"card"` shows Power at the reading scale with a switch, PM2.5 with its
  air category, filter life, a segmented Mode control, a fan-level stepper, and
  Display and Child lock switches. A control appears only when its role is bound
  and the Entity supports `set`. The air category comes from the
  [scale](../../entitytypes/README.md#scales) the PM2.5 Entity declares; Levoit
  and ESPHome `pm25` sensors declare `epa_pm25_2024`, EPA's 2024 breakpoints
  (Good to 9.0, then 35.4, 55.4, 125.4, and 225.4 µg/m³): Good, Moderate,
  Unhealthy for sensitive groups, Unhealthy, Very unhealthy, and Hazardous. They
  are 24-hour outdoor bands applied to an instant indoor reading, which Source
  states. A PM2.5 Entity without a scale shows no category. When `mode` is bound, has a `manual` choice, and shows another mode,
  the stepper draws the stored manual level hollow; stepping still sends the next
  level, and the card claims nothing about the resulting mode. Filter life at or
  below 10 % adds **Replace the filter soon**.
- `layout:"tile"` is a ToggleTile-style power press that also shows the mode and
  PM2.5 with its category. It uses `power`, `mode`, and `pm25`; other bound roles
  appear only in Source.

Only PM2.5 and filter-life changes light AirPurifier's afterglow. Power and
settings changes don't, so an optimistic Observation published after a
Command never reads as a Command result.

Cover binds one `hearth.cover/v1` Entity's root. Its State is a reported
integer `position` (0 closed, 100 open) and a `motion` of idle, opening, or
closing. Core checks the Entity's type on presentation and save.

- `layout:"card"` draws the cover at its reported position beside the State in
  words: Closed at 0 %, Open at 100 %, Partly open between them, or Opening and
  Closing while it moves, with the percentage beneath. Open (`set` position 100)
  and Close follow when the Entity supports `set`; Stop appears independently
  when it supports `stop`. While a position Command is pending, the drawing marks the
  requested position with a dashed line.
- `layout:"tile"` is a whole-card press: it opens a closed cover, closes an open
  or partly open one, and stops one that is moving or has a pending position
  Command. A partly open cover reads **Open** with **40 % open** on its own row.
  Every tile row is one fixed line, so the tile never changes height while in
  use; its status line uses short words such as **Rejected.** and keeps the full
  sentence in the tooltip and for screen readers.
- `confirm_open`, true when omitted, makes Open wait for a second press within
  4 seconds, even at a reported 100 %: Open becomes **Confirm**, and the
  tile says **Press again.** Closing and Stop are always one press. Hearth can't
  tell a garage door from a shade, so the guard defaults on for every cover; set
  it false for shades.
- Open and Close are never disabled at the ends, because a reported position can
  be estimated or uninitialized.
- Stop completes once it is dispatched. The card says **Sending Stop…**, then
  **Stop sent.**, never that the cover stopped; the reading changes when the
  cover reports. If the cover still reports motion 3 seconds after Stop was sent,
  the line says so as a warning. Stop also hides the earlier position Command,
  whose later timeout would otherwise read as a failure.
- While a cover moves or has a Command pending, its State is re-read every
  second instead of every 10 seconds, so the drawing and percentage follow the
  travel. A change to a displayed position or motion that had held still lights
  the afterglow; the changes that follow during travel, and identical reports,
  stay dark.

Thermostat binds one `hearth.thermostat/v1` Entity's root and reads its whole
State and support. Core checks the Entity's type through the required `mode`
field on presentation and save. The card has no layout prop.

- The card leads with the targets the current mode uses. A device with
  `set_range` shows the low target as **Heat to** in heat, the high target as
  **Cool to** in cool, and both in heat & cool and auto; a device with
  `set_target` shows its one target, labeled **Target** outside heat and cool.
  Off and fan-only show the mode where the targets go. A device with neither
  setter shows the targets it reports, without controls.
- Targets show in the household unit with the quantity's digits and no trailing
  `.0`. Each − or + press moves to the next whole 1 °F or 0.5 °C step, converts
  it to integer milli-Celsius, and sends `set_target` or `set_range`. A range
  write carries both targets. A press is disabled outside the advertised
  `temperature_minimum` and `temperature_maximum`, when it would put the low
  target above the high target, for a disabled Entity, and when the household
  unit is neither °F nor °C.
- A line names the mode and activity, such as **Heat & cool · Heating**.
  Activity `off` beside another mode reads **Not running**. Inside temperature
  and humidity follow as reading rows; only those rows light the afterglow, so
  a target set by a Command never lights it.
- Mode is a segmented control for up to four advertised modes and a select for
  more. Fan is a select of the exact advertised choices. Each control appears
  only when the Entity supports its Operation.
- While a target Command is pending, the target shows the requested value with
  a dashed violet underline, and a pending mode Command shows the requested
  mode's targets. One shared line reports pending and failed Commands. If the
  device rounds a target to its own increment, the reported setting doesn't
  match and the Command ends unconfirmed; the line says so.
- The target area keeps the same height in every mode, so changing the mode or
  a target never moves the card.

### MediaPlayer

MediaPlayer binds the root of one `hearth.mediaplayer/v1` Entity. Use `label`
to override the speaker's name and `layout:"tile"` for a compact control.

- The default `layout:"card"` shows playback, track and credits, artwork, elapsed
  and total time, and supported controls. It fetches artwork from the same
  Core it reads State from, not from the speaker's server. Missing or failed
  artwork uses a speaker plate. Missing timing and credits don't resize the card.
- The playhead advances once per second from the reported anchor while playing
  and freezes while paused. The local tick doesn't light the afterglow. A
  newer Observation that changes playback, title, artist, volume, or mute can.
- Play, Pause, and Stop follow the speaker's supported playback states. Previous
  and Next require both skip Operations. Seeking also requires a known playhead
  and duration. Volume and seek send the latest requested value. Skip and seek
  are dispatched: the Operation was accepted, and the card reads the result
  from the next Observation, not the Command response.
- One reserved line shows pending and rejected Commands. A grouped speaker is
  marked **Grouped**; the adapter refuses controls until it is ungrouped.
- The tile shows playback, track and artist, and a volume or grouping summary.
  Press anywhere on it to play or pause (or stop if Pause isn't supported).
  The Source button remains separate.

Grid accepts 1–4 columns as a ceiling. Two kinds of grid use a 160px minimum
and can retain two columns on phones: grids made only of ToggleTiles,
tile-layout AirPurifiers, Covers, and MediaPlayers, and grids made only of
Metric, State, and Gauge cards. Other grids keep the 248px minimum and single-column
phone layout.
Metering ToggleTiles span the full row on phones, with tighter spacing and the
measurement opposite the power State.
Each metering card uses its content height rather than stretching to a neighbor
with an additional reading. Narrow ordinary ToggleTiles use the compact
reading scale and omit only the visual observation-label prefix; their time's
accessible label and Source retain the full evidence.

The view catalog advertises scalar field/type pairs and Device references, and rejects actions,
expressions, URLs and arbitrary properties. Definitions never declare arbitrary
Operations or Command parameters. ToggleList's `all_off` opts into native group
presentation; control eligibility still derives from live Entity support.

## Controls

A card derives its controls from the bound Entities: an Operation listed in an
Entity's current support is controllable. A light composite whose power Entity
supports `set` shows a power switch, and one whose brightness Entity supports
`set` shows a brightness slider from 1 to 100 %. Only the switch turns a light
off. A disabled Entity's control is disabled. Entity availability doesn't
disable a control, because Core still attempts a Command for an unavailable
Entity whose Adapter is healthy. Controls work wherever a view renders: saved
dashboards, the canvas, and conversation replies.

A light with a settable color-temperature, RGB, or hue/saturation Entity shows
a color-wheel button beside **On** or **Off**. The observed swatch stays
display-only; brightness appears above its slider rather than beside **On**.
Read-only lights retain their brightness reading. The button opens an anchored
desktop popover or a modal phone sheet, outside the card grid. The wheel and
hue/saturation sliders select color; RGB and hex forms accept precise values.
Native RGB channels remain exact. Hue/saturation-only lights convert RGB input
and state that limitation without changing brightness. White temperature shows
mireds and equivalent Kelvin, using the Entity's bounds and absolute step
multiples. Ambiguous endpoints and unsupported XY-only controls are omitted.
Choosing a tab or opening the picker sends nothing. A color set changes mode
through the upstream light; the read-only color-mode Entity receives no Command.
Pending and failure feedback reuses the card's existing control-status rows.
Concurrent brightness, white, and color requests share a concise summary;
**Details** opens every request's pending value or failure in the picker.
Power keeps its own reserved row when a brightness slider exists. If only color
is writable, a **Pending** or **Failed** label beside the wheel and an accessible announcement provide
feedback without adding a row. Full details remain in the picker.

Only a gesture sends a Command: a switch press, the end of a slider drag, or
keyboard steps that have settled for half a second, or an exact-value form
submission. Reading, rendering,
refreshing and saving never send one. Controls use the existing
`POST /v1/entities/{entity_id}/commands`, which waits for the Command outcome.

One `CommandQueue` per Core connection, beside the read cache, holds each
Entity's control state, so every card showing that Entity agrees. Each Entity
Operation has at most one Command in flight and one queued value; a newer value
replaces the queued one. Cover positions and Stop are the exception: their
Adapter writes each Command without waiting for an earlier target, so a newer
request is sent at once and only its outcome is shown. While a Command is pending, the control shows the
requested value with **Turning on…** or **Setting brightness to 40 %…**, and
the reading keeps showing observed State. A satisfied Command re-reads every
State entry at once; a read already in flight is followed by one more, because
it may predate the change. The pending line clears when that read lands. Each
control reserves the row for that line, so the card doesn't move when the line
appears and clears. A card with more than two controls, such as an AirPurifier
card, reserves one shared line instead: it shows the most recently changed
control's pending words, or its failure prefixed by the control's name, such as
**Fan level: Rejected.** A failure returns the control to observed State and
shows a short message on the reserved line until the next request. Screen
readers and the tooltip get the full sentence, including whether the change
may still apply after a timeout or a lost connection. A change to a
reading that had held still lights the afterglow regardless of cause, except for
AirPurifier's power and settings readings.

Moving the brightness slider while a light is off sends only `brightness.set`.
Zigbee2MQTT and Z-Wave lights normally turn on as a result; a device that
doesn't stays Off on the card.

## Compatibility

`schema_version` identifies the envelope/graph format; `catalog_version` identifies
component and binding semantics. Additive changes preserve old definitions.
Breaking semantics require a new major version and retained old support or an
explicit migration preview. Reading never migrates or saves automatically.

Stored definitions remain raw JSON in read responses. Unsupported nodes become
placeholders; unsupported containers suppress their subtree. Unsupported majors
or invalid graphs produce a whole-view fallback. Original JSON is downloadable,
and definition edits and customization remain disabled while content is
unsupported. Explicit revision-checked deletion remains available.

## Agent integration

Eino owns iteration, parallel dispatch, native call identities, instructions,
skill loading and dangling-call repair. Hearth extends its existing trace hooks
with product projections. A view event follows the successful tool-result commit,
even if final prose later fails. Failed writes and input-only repair placeholders
cannot create view evidence. Private Responses continuation items stay private
and unchanged. See [agent skills](agent-skills.md) for provider migration.

## Persistence and deployment

Entity-detail and aggregate-history reads always return paired `canonical` and
`display` trees, without representation flags. Deploy Core and web together;
older clients expecting `state.value` or single-history metrics must migrate.
The units change left collections, embedded Device Entities, PATCH responses,
and MCP results in their single representation. It does not rewrite stored observations or
require a database reset. See [quantity metadata and read units](units.md) for
the Core-first Adapter rollout and rollback constraints.

The earlier State-field cutover required a fresh database and coordinated Core, SDK and
Adapter versions. Fixed units no longer appear in support JSON, and brightness
support contains neither native maximum nor step. Old support data
is unsupported; there is no compatibility decoder or migration for that historical
cutover. An operator upgrading from before that cutover must stop writers and
reset the database before restarting the new runtime (or
choose a separate fresh fixture path). Do not delete `.data/` wholesale: preserve
design assets, screenshots, recordings, verification evidence and local specs.
Recreate fixture Entities and explicitly seed saved dashboards; generated drafts
still never save themselves. A retained old backup requires its matching old
runtime/configuration, not the new runtime.

Migrations 26 and 27 add the accepted-observation time index and independent
dashboard table. They do not rewrite existing conversation or device evidence.
Rolling back migration 27 drops saved dashboards; migration 26 drops only its
index. Keep a database backup when rolling back a deployment.

The checked-in schema is embedded in Go. Regeneration needs installed frontend
dependencies and runs through the normal mise generation task. The web container
build uses the repository root context (`mise run web-docker-build`) so shared
contract examples are available to typechecking.
