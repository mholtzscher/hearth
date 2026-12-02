# Daily outlook

- **Status:** Approved 2026-12-02. One open decision (O1, the card's visual layout) blocks only D6.
- **Checkpoint:** Playbook: spec implementation. Worktree `~/code/worktrees/hearth/feat-entitytypes-daily-outlook`, branch `feat/entitytypes-daily-outlook` from `origin/main` `5603cbf`. Scope now: D1–D5 and D7; D6 waits on O1. Done: D1 (plus scalar-valued map binding in the generator, needed for `values`), D2, D3, D4. Current step: full validation and PR 1. Evidence: focused Go tests pass; e2e `TestOutlookPresentationThroughCore` (2.8 KB for 4 cells) and `TestAllergyCompanionCoreJourney` (household detail read 8,975 bytes for 2 days, about 22 KB for 5) pass.
- **Type:** Feature plan
- **Date:** 2026-12-01
- **Effort:** 5–7 focused engineering days, medium confidence. The main uncertainty is the generator hook (D1) and the card UI, which waits on O1.
- **Prototype:** `outlook.html`, a throwaway mock kept outside the repository. It shows the matrix layout (A), the day-rows layout (B), and the same card fed by AQI, UV, heat-risk, and hourly UV data.

## Problem statement

**Who:** Household members who check allergy conditions before going outside, and the built-in Agent that answers "how bad is pollen this week?" and composes views.

**What:** The AccuWeather Adapter publishes only today's levels and counts as Entities. Days two to five exist only in the `get_allergy_forecast` Adapter Function. A view card cannot call a Function: Read bindings name Entities and Devices only (`internal/modules/dashboards/view_bindings.go:66-91`). So no dashboard can show when ragweed peaks this week. The Function also makes a new provider request on every call (`docs/guides/accuweather.md`, "Query the allergy outlook"), so the Agent spends quota on each question.

**Why it matters:** The outlook is the reason to read an allergy forecast. Today's level alone does not tell you whether to plan around Thursday.

**Evidence:**

- The poll already requests the 5-day daily forecast (`internal/adapters/accuweather/client.go:83`), decodes every day (`internal/adapters/accuweather/decode.go:47-82`), and then keeps only today (`internal/adapters/accuweather/model.go:63-69`). Publishing the outlook costs no extra provider calls.
- Other forecasts have the same shape: a value per day for each of several readings, where each reading has named bands. Examples are AirNow AQI forecasts (`us_aqi`), UV index forecasts (`who_uv`), Google Pollen (UPI 0–5), and NWS HeatRisk (0–4). The prototype draws them with the same card.

## Proposed solution

Add a general Entity type, `hearth.dailyoutlook/v1`. Each Entity declares its **series** in support. A series is one named reading, such as Ragweed or AQI. Each series has a unit, a quantity kind, a range, and a required scale (the `quantityscale` bands that the Gauge already uses). A series may also declare one unscaled **detail**, such as a pollen count. State holds up to 8 consecutive local days. Each day maps series keys to values and details.

Core projects the type the way it projects `dailyforecast/v1` today. A hand-written presenter converts each cell into household units and emits per-cell quantity metadata, including the resolved scale. The entity-type generator cannot derive fields from arrays (`internal/cmd/entitytypegen/state_fields.go:95-99`), so the type's semantic checks cannot come from annotations. A small generator extension lets a manifest name a validation package. Generated `ValidateSupport` and `ValidateState` then call that package, so the SDK and Core reject the same invalid outlooks.

The AccuWeather Adapter registers one outlook Entity, **Allergy outlook**, and publishes it from the existing poll. The Adapter also drops `get_allergy_forecast`. That Function shipped in 0.33.0 on 2026-12-02, less than a day before this work started; the removal is an ordinary change without a breaking-change marker, by decision on 2026-12-02.

A new **Outlook** card binds one outlook Entity. It can show a subset of the series, in a chosen order, and a chosen number of days. This spec fixes the card's data contract, validation, and authoring. The visual layout stays open (O1) until another prototype round.

```mermaid
flowchart LR
  AW[AccuWeather 5-day forecast] -->|one poll| AD[AccuWeather Adapter]
  AD -->|today's levels and counts| NS[numericsensor/v1 Entities] --> G[Gauge / GaugeList]
  AD -->|all days| OL[dailyoutlook/v1 Entity] --> P[Core outlook presenter] --> C[Outlook card]
  P --> AG[Agent get_entity]
```

*Proposed. The left branch exists today. The right branch is new.*

## Scope and deliverables

The deliverables ship as two pull requests. PR 1 (D1–D4) carries the type, the projection, and the Adapter, and does not depend on O1. PR 2 (D5–D7) carries the card and its authoring, after O1 is decided. Each PR has one commit per deliverable.

| ID | Outcome | Effort | Owning paths | Depends on | Acceptance |
| --- | --- | --- | --- | --- | --- |
| D1 | A manifest can name a validation package. Generated `ValidateSupport` and `ValidateState` call that package's functions after the existing rules. | S | `internal/cmd/entitytypegen/`, `entitytypes/entitytype-manifest.schema.json`, `entitytypes/README.md` | — | A1 |
| D2 | The `hearth.dailyoutlook/v1` type exists with its schemas, examples, and the `entitytypes/outlook` validation package. Generated code, the SDK facade, and the Core catalog include it. | M | `entitytypes/dailyoutlookv1/` (new), `entitytypes/outlook/` (new), generated outputs | D1 | A2, A3 |
| D3 | Core projects outlook State in household units, with per-cell quantity metadata and resolved scales, over HTTP, MCP, and history. The scripted simulator, the starter-question type words, and the glossary know the type. | M | `internal/modules/devices/`, `internal/adapters/scripted/registry.go`, `internal/modules/agent/starter_question_prompt.go`, `configs/scripted.simulator.yaml`, `docs/reference/units.md`, `GLOSSARY.md` | D2 | A4, A5 |
| D4 | The AccuWeather Adapter publishes **Allergy outlook** on every poll and registers no Functions. Its guide and the Adapter Function reference agree. | M | `internal/adapters/accuweather/`, `internal/app/accuweather/`, `docs/guides/accuweather.md`, `docs/reference/adapter-functions.md` | D2 | A6, A7, A8 |
| D5 | The `Outlook` card's portable contract, Core binding validation, `compose_view` authoring, the `set_forecast_periods` edit, and the browser data read exist. | L | `web/src/features/views/cards/outlook/schema.ts` (new), `web/src/features/views/bindings/outlook.ts` (new), catalog, `contracts/views/v1/`, `internal/modules/dashboards/`, `internal/modules/agent/compose_view*` | D3 | A9, A10, A11 |
| D6 | The `Outlook` card renders the layout chosen in O1, with the shared card frame, card states, band tooltip, stories, and design and reference docs. | L | `web/src/features/views/cards/outlook/` (new), renderer, editor, `web/.storybook/fixtures.ts`, `DESIGN.md`, `docs/reference/dashboards.md` | D5, O1 | A12, A13 |
| D7 | Entity detail and Entity history show an outlook as a summary, not raw JSON. | S | `web/src/features/entities/forecast-summary.ts`, `web/src/features/entities/entity-state-history.tsx`, `web/src/pages/entity-detail-page.tsx` | D3 | A14 |

## Non-goals

- **Hourly outlooks.** A later `hearth.hourlyoutlook/v1` would follow the `hourlyforecast`/`dailyforecast` split. The prototype's merged-run hourly layout is not in scope.
- **History of past outlooks.** History stores each outlook snapshot like any other State. No card compares a forecast with what happened.
- **Generator support for annotated arrays.** D1 adds a validation hook. It does not teach the generator to derive State fields from array items.
- **Outlook values as Automation conditions.** Conditions read scalar State fields. "Ragweed is at least 4 on any of the next three days" is out of scope. Today's level Entities still serve conditions.
- **New AccuWeather items.** UV and other `AirAndPollen` entries stay ignored, as `decodeLevels` ignores them today.
- **Removing today's level and count Entities.** They keep feeding Gauge, history, and Automations.

## Types

### Entity type `hearth.dailyoutlook/v1` (new, `entitytypes/dailyoutlookv1/`)

Support declares the series. JSON Schema enforces shape and size. The `entitytypes/outlook` package enforces relations that JSON Schema cannot express (see Interfaces).

```jsonc
// entitytypes/dailyoutlookv1/support.schema.json (abridged)
{
  "type": "object", "additionalProperties": false,
  "required": ["state", "operations"],
  "properties": {
    "operations": {"type": "object", "maxProperties": 0},
    "state": {
      "type": "object", "additionalProperties": false, "required": ["series"],
      "properties": {
        "series": {
          "type": "array", "minItems": 1, "maxItems": 8,
          "items": {
            "type": "object", "additionalProperties": false,
            "required": ["key", "name", "unit", "quantity_kind", "minimum", "maximum", "scale"],
            "properties": {
              "key": {"type": "string", "pattern": "^[a-z][a-z0-9_]{0,31}$"},
              "name": {"type": "string", "minLength": 1, "maxLength": 64},
              "unit": {"type": "string", "minLength": 1, "maxLength": 32},
              "quantity_kind": {"type": "string", "minLength": 1, "maxLength": 64},
              "minimum": {"type": "number"},
              "maximum": {"type": "number"},
              "scale": {"$ref": "#/$defs/scale"},
              "detail": {
                "type": "object", "additionalProperties": false,
                "required": ["name", "unit", "quantity_kind", "minimum", "maximum"],
                "properties": {
                  "name": {"type": "string", "minLength": 1, "maxLength": 64},
                  "unit": {"type": "string", "minLength": 1, "maxLength": 32},
                  "quantity_kind": {"type": "string", "minLength": 1, "maxLength": 64},
                  "minimum": {"type": "number"},
                  "maximum": {"type": "number"}
                }
              }
            }
          }
        }
      }
    }
  },
  // copied unchanged from entitytypes/numericsensorv1/support.schema.json:18-45:
  // {standard} or {kind, bands[2..8]}
  "$defs": {"scale": {}}
}
```

```jsonc
// entitytypes/dailyoutlookv1/state.schema.json (abridged)
{
  "description": "One daily outlook snapshot. Periods are consecutive local days in strictly increasing order; the first is the earliest day the source still forecasts. Values are modeled predictions, not measurements. An absent value is unknown, never zero.",
  "type": "object", "additionalProperties": false, "required": ["periods"],
  "properties": {
    "periods": {
      "type": "array", "minItems": 1, "maxItems": 8,
      "items": {
        "type": "object", "additionalProperties": false, "required": ["date", "values"],
        "properties": {
          "date": {"type": "string", "pattern": "^[0-9]{4}-[0-9]{2}-[0-9]{2}$",
                   "description": "Calendar day at the forecast location, YYYY-MM-DD."},
          "values": {"$ref": "#/$defs/byKey", "description": "Each series' value in its canonical unit."},
          "details": {"$ref": "#/$defs/byKey", "description": "Each series' detail value in its canonical unit."}
        }
      }
    }
  },
  "$defs": {
    "byKey": {"type": "object", "maxProperties": 8,
              "propertyNames": {"pattern": "^[a-z][a-z0-9_]{0,31}$"},
              "additionalProperties": {"type": "number"}}
  }
}
```

The type has no `starts_at`, unlike `dailyforecast/v1`. AccuWeather dates a day at 07:00 local time, so `starts_at` would have to invent a midnight. The card needs only `date`, which it compares with the viewer's local date, as the daily Forecast card does.

The manifest names the validation package (D1):

```json
{
  "manifest_version": 1,
  "type": "hearth.dailyoutlook/v1",
  "state_schema": "state.schema.json",
  "support_schema": "support.schema.json",
  "validation_package": "outlook",
  "operations": {},
  "examples": "examples.json"
}
```

### Manifest schema (modify, D1)

```diff
diff --git a/entitytypes/entitytype-manifest.schema.json b/entitytypes/entitytype-manifest.schema.json
@@
     "support_validation": {
       "type": "array",
       "items": {"$ref": "#/$defs/rule"}
     },
+    "validation_package": {
+      "type": "string",
+      "pattern": "^[a-z][a-z0-9]{0,31}$",
+      "description": "A package under entitytypes/ whose ValidateSupport(any) and ValidateState(any, any) run after the generated rules. Use it only for relations that rules and annotations cannot express."
+    },
     "stateless": {"type": "boolean", "default": false},
```

### Core quantity metadata (unchanged shape)

`QuantityMetadata` (`internal/modules/devices/quantity_presentation.go:26-34`) already carries `Scale`. Outlook cells reuse it unchanged. The metadata keys are concrete pointers, as forecast keys are (`docs/reference/units.md:144-149`):

- `/periods/<i>/values/<series key>` carries the unit, label, fraction digits, range, and resolved scale.
- `/periods/<i>/details/<series key>` carries the unit, label, fraction digits, and range. It has no scale.

A key is present only when that cell is present in State.

### Portable card contract (new, `web/src/features/views/cards/outlook/schema.ts`)

This file is the source of `contracts/views/v1/view.schema.json` through `web/scripts/generate-view-schema.ts`.

```ts
import { z } from "zod";

import { plainText } from "../../catalog/primitives";
import { typedReading } from "../weather/schema";

export const outlookType = "hearth.dailyoutlook/v1";

const seriesKey = z.string().regex(/^[a-z][a-z0-9_]{0,31}$/);

export const outlookSchema = z.strictObject({
  label: plainText(120).optional(),
  source: typedReading(outlookType).describe(
    "A daily outlook Entity. The card shows each series' band for each upcoming day."
  ),
  series: z
    .array(seriesKey)
    .min(1)
    .max(8)
    .refine((keys) => new Set(keys).size === keys.length, "Series must be distinct.")
    .describe("Series keys to show, in order. Defaults to every series in support order.")
    .optional(),
  periods: z
    .number().int().min(3).max(8)
    .describe("Days to show. Defaults to every upcoming day.")
    .optional(),
});
```

If O1 settles on both layouts, D6 adds an optional `style` key to this schema. That change is additive.

### Authoring input (`compose_view`, model-visible)

```diff
diff --git a/internal/modules/dashboards/compose_view_cards.go b/internal/modules/dashboards/compose_view_cards.go
@@
+type outlookProps struct {
+	labeledEntity
+
+	Series  []string `json:"series"`
+	Periods *int     `json:"periods"`
+}
```

### Browser read model (new, `web/src/features/views/bindings/outlook.ts`)

```ts
export interface OutlookSeries {
  key: string;
  name: string;
  detailName?: string;
}

export interface OutlookCell {
  value: number;
  quantity: Quantity; // carries scale
  detail?: { value: number; quantity: Quantity };
}

export interface OutlookReading {
  series: OutlookSeries[]; // support order
  periods: { date: string; cells: Record<string, OutlookCell> }[];
  observed_at: string;
}
```

## Interfaces

### Validation package (new, `entitytypes/outlook/outlook.go`, D2)

This package cannot import `dailyoutlookv1`, because the generated code imports it. So it takes `any` and decodes JSON, as `quantityscale.ValidateSupport` does (`entitytypes/quantityscale/quantityscale.go:201-242`).

```go
// Package outlook checks the relations of a daily outlook that its JSON
// Schemas cannot express.
package outlook

// ValidateSupport rejects support whose series repeat a key, pair a unit with
// a quantity kind that quantitykind does not accept, declare minimum >= maximum,
// or declare a scale that quantityscale.Validate rejects for the series' unit
// and range. A detail's unit, kind, and range follow the same checks.
func ValidateSupport(support any) error

// ValidateState rejects State whose dates do not strictly increase, whose
// values or details name a key that support does not declare (or a detail the
// series does not declare), whose value falls outside its series' range, or
// whose value is fractional when the series' scale has kind category.
func ValidateState(support any, state any) error
```

Errors are plain `error` values that name the series key and the rule, for example `series "ragweed_pollen": value 6 is above the maximum 5`. Core reports them the same way as any generated validation failure.

### Generator hook (modify, D1)

```diff
diff --git a/internal/cmd/entitytypegen/render_behavior.go b/internal/cmd/entitytypegen/render_behavior.go
@@ func renderBehavior(model entityTypeModel) output {
 	source.WriteString("func ValidateState(support Support, state State) error {\n")
 	writeValidationRules(&source, model.StateValidation, "\t")
+	if model.ValidationPackage != "" {
+		fmt.Fprintf(&source, "\tif err := %s.ValidateState(support, state); err != nil { return err }\n", model.ValidationPackage)
+	}
 	source.WriteString("\treturn nil\n}\n\n")
 	source.WriteString("func ValidateSupport(support Support) error {\n")
 	writeValidationRules(&source, model.SupportValidation, "\t")
 	writeQuantityValidation(&source, model.StateFields)
 	writeScaleValidation(&source, model.StateFields)
+	if model.ValidationPackage != "" {
+		fmt.Fprintf(&source, "\tif err := %s.ValidateSupport(support); err != nil { return err }\n", model.ValidationPackage)
+	}
 	source.WriteString("\treturn nil\n}\n\n")
```

`behaviorImports` adds `github.com/mholtzscher/hearth/entitytypes/<package>`. Model loading in `main.go` checks that `entitytypes/<package>/` exists and is not itself an Entity-type directory, so a typo fails generation rather than compilation.

### Core projection (modify, D3)

```diff
diff --git a/internal/modules/devices/quantity_presentation.go b/internal/modules/devices/quantity_presentation.go
@@ func (presenter *Presenter) Entity(
 	if view.Entity.TypeID == EntityTypeHourlyforecastV1 || view.Entity.TypeID == EntityTypeDailyforecastV1 {
 		return presenter.forecast(view, units)
 	}
+	if view.Entity.TypeID == EntityTypeDailyoutlookV1 {
+		return presenter.outlook(view, units)
+	}
```

```go
// internal/modules/devices/quantity_outlook.go (new)

// outlook projects each present value and detail through a NumericField built
// from its series' fixed unit, kind, and range, converts the series scale's
// band starts with the value's conversion, and writes metadata under
// /periods/<i>/values/<key> and /periods/<i>/details/<key>. Canonical reads
// leave values unchanged and still return the metadata. An Entity without
// State returns empty metadata.
func (presenter *Presenter) outlook(view EntityWithState, units ReadUnits) (EntityWithState, map[string]QuantityMetadata, error)
```

`resolveScale` (`quantity_presentation.go:112-141`) reads a scale through a support reference. Split it so the band conversion can take a scale already read from support:

```diff
diff --git a/internal/modules/devices/quantity_presentation.go b/internal/modules/devices/quantity_presentation.go
@@
 func resolveScale(reference SupportReference, support json.RawMessage, unit string, conversion Affine) (*quantityscale.Scale, error) {
-	// reads the value, resolves it, and converts each band start
+	// reads the value at reference.Path, then calls projectScale
 }
+
+// projectScale expands a declared scale and converts its band starts with conversion.
+func projectScale(raw json.RawMessage, unit string, conversion Affine) (*quantityscale.Scale, error)
```

HTTP detail, collection, PATCH, and MCP `get_entity` reads all go through `Presenter.Entity` (`internal/modules/devices/httpapi/get_entity.go:142-199`, `internal/modules/devices/mcpapi/get_entity.go:66-78`). So they need no change.

### AccuWeather Adapter (modify, D4)

```diff
diff --git a/internal/adapters/accuweather/adapter.go b/internal/adapters/accuweather/adapter.go
@@
-func (a *Adapter) Functions() []adapter.Function { return a.client.functions() }
-
@@ func (a *Adapter) poll(ctx context.Context, ids map[string]string) error {
 	availability, err := a.publishLevels(publication, ids, forecast.todayLevels(), received)
 	if err != nil {
 		return err
 	}
+	outlook, err := a.publishOutlook(publication, ids, forecast, received)
+	if err != nil {
+		return err
+	}
+	availability = append(availability, outlook)
 	return a.session.ReportEntityAvailability(publication, availability)
 }
```

```go
// internal/adapters/accuweather/outlook.go (new)

const outlookKey = "allergy-outlook"

// outlookSupport declares one series per catalog item, in catalog order:
// tree_pollen, grass_pollen, ragweed_pollen, mold, air_quality. Each series
// uses category_level, unit "1", range 1..maximumLevel, and the item's
// category scale. Counted items declare detail {name "Count", unit "/m³",
// kind allergen_concentration, range 0..maxCount}.
func outlookSupport(items []item) dailyoutlookv1.Support

// publishOutlook publishes one Observation holding every decoded day, with
// each valid level under values and each valid count under details. It
// reports the Entity available. A day whose items are all invalid stays in
// the outlook with empty values, so dates remain consecutive.
func (a *Adapter) publishOutlook(ctx context.Context, ids map[string]string, forecast AllergyForecast, received time.Time) (adapter.EntityAvailabilityReport, error)
```

A failed provider request already marks the Adapter unhealthy and publishes nothing (`adapter.go:88-104`). The outlook keeps its last State then, as the level Entities do. `decodeForecast` already rejects responses with no days or no levels. So a successful poll always has a publishable outlook.

Removing the Function deletes `functions.go`, `function_schemas.go`, `functions_test.go`, and `client.functions()`. `internal/app/accuweather/run.go` stops starting a Function server and drops `functionsWithLifetime` (`run.go:57-61,96-108`).

### Dashboards: binding and validation (modify, D5)

- `internal/modules/dashboards/view.go` adds `outlookNode = "Outlook"`.
- `view_bindings.go` registers `outlookNode: outlookBindings` and adds `outlookValueKind`. `bindingUnit` skips unit checks for that kind, as it does for forecasts.
- New `view_outlook_bindings.go`:

```go
const dailyOutlookType = "hearth.dailyoutlook/v1"

// outlookBindings reads source, series, and periods. It sets ValueKind to outlookValueKind.
func outlookBindings(raw json.RawMessage) ([]binding, error)
```

- `validateBindingShape` accepts `outlookValueKind` only with `field: ""` and `entity_type: hearth.dailyoutlook/v1`. Otherwise it returns `invalid_definition` "An Outlook reads a whole daily outlook Entity."
- On present and save, Core reads the Entity's support and rejects a `series` key that support does not declare, naming the key: "Outlook series "x" is not in this Entity's forecast." AirPurifier checks its mode choices against support the same way.
- `compose_view_cards.go` adds `outlookProps.compile`. It resolves the root of a `hearth.dailyoutlook/v1` Entity, copies `series` and `periods`, and checks `periods` against 3–8.
- `edit_view.go`: `set_forecast_periods` targets `[]string{forecastNode, outlookNode}`. For an Outlook it checks 3–8.
- `internal/modules/agent/compose_view.schema.json` adds an Outlook arm: `entity_id`, `label`, `series` (key array), and `periods`. Its description reads "Modeled daily bands for readings such as pollen, air quality, or UV, not station readings. Omit series to show all."
- `compose_view.go` instructions name the Outlook for multi-day banded forecasts and the Gauge for today's single reading.

The card uses one of the view's 16 references (`view.go:13-17`).

### Browser read (new, D5)

```ts
// web/src/features/views/bindings/outlook.ts

/** Reads the paired Entity State through the shared entityStateRequest cache.
 *  It attaches quantities["/periods/<i>/values/<key>"] and
 *  quantities["/periods/<i>/details/<key>"] to each present cell, and throws
 *  when a present cell lacks metadata. Missing cells stay absent. */
export const useOutlook: (source: TypedReading) => Resolved<OutlookReading>;
```

`web/src/features/views/bindings/entity.ts:138-143` routes `hearth.dailyoutlook/v1` to this reader instead of the generic field path.

### Card behavior (D6, independent of layout)

The visual layout waits on O1. These rules hold for any layout:

- The card uses the shared card frame and the card-state table (`DESIGN.md`, "Card frame" and "Card states").
- Each cell shows its band's words. A cell's tone comes from its band's concern, through Gauge's `toneOf` (`web/src/features/views/cards/gauge/scale.ts:7-14`). Color never carries meaning alone.
- Hovering, tapping, or focusing a cell names the band, its extent (`extentWords`), the series, the value (`valueWords`), and the detail if present. Arrow keys move between cells. Escape closes the tooltip.
- An absent cell is dashed and reads "No forecast". A day past the viewer's local date drops at each minute without a refetch. A series that is configured but missing from support reads "Not in this forecast" on its row.
- The summary line names the worst cell. "Worst" means the highest concern, then the highest band position, then the earliest day. For example: "Ragweed extreme on Thursday".
- Fixed row and cell heights follow the stable-height rule. When the days do not fit, they scroll sideways, as the hourly Forecast card does.
- An unavailable or disabled Entity keeps its last outlook, dimmed.
- The afterglow lights when a refresh changes a displayed band or detail.

## Project layout

```text
entitytypes/
├── entitytype-manifest.schema.json   # modify — validation_package
├── README.md                          # modify — validation packages; outlook series
├── dailyoutlookv1/                    # new — manifest, schemas, examples, generated code
└── outlook/
    ├── outlook.go                     # new — ValidateSupport, ValidateState
    └── outlook_test.go                # new
sdk/adapter/dailyoutlookv1/            # new (generated) — typed facade
internal/cmd/entitytypegen/
├── main.go                            # modify — load and check validation_package
├── render_behavior.go                 # modify — emit calls and import
└── *_test.go                          # modify — hook rendering and missing-package error
internal/modules/devices/
├── quantity_presentation.go           # modify — dispatch; split projectScale
├── quantity_outlook.go                # new — outlook projection
├── quantity_outlook_test.go           # new
└── zz_generated_entitytypes*.go       # modify (generated)
internal/adapters/
├── scripted/registry.go               # modify — register the type's schemas
└── accuweather/
    ├── outlook.go                     # new — support, observation, publish
    ├── outlook_test.go                # new
    ├── adapter.go                     # modify — publish outlook; drop Functions
    ├── registration.go                # modify — append the outlook descriptor
    ├── functions.go                   # delete
    ├── function_schemas.go            # delete
    ├── functions_test.go              # delete
    └── adapter_test.go                # modify — counts, support, availability
internal/app/
├── accuweather/run.go                 # modify — no Function server
├── accuweather/journey_e2e_test.go    # modify — outlook replaces the Function check
└── hearthd/quantity_presentation_e2e_test.go  # modify — outlook HTTP and MCP reads
internal/modules/dashboards/
├── view.go                            # modify — outlookNode
├── view_bindings.go                   # modify — extractor, value kind, unit bypass
├── view_outlook_bindings.go           # new — binding shape; series vs support
├── view_outlook_card_test.go          # new
├── compose_view_cards.go              # modify — outlookProps
└── edit_view.go                       # modify — set_forecast_periods for Outlook
internal/modules/agent/
├── compose_view.schema.json           # modify — Outlook arm
├── compose_view.go                    # modify — instructions
├── compose_view*_test.go              # modify
└── starter_question_prompt.go         # modify — typeWords "dailyoutlook" → "daily outlook"
contracts/views/v1/
├── view.schema.json                   # modify (generated)
└── examples.json                      # modify — valid and invalid Outlook cases
web/src/features/views/
├── bindings/outlook.ts                # new — useOutlook
├── bindings/entity.ts                 # modify — route the type
├── cards/outlook/                     # new — schema, card, editor, stories, tests
├── catalog/index.ts                   # modify — register Outlook
├── renderer/view-renderer.tsx         # modify
└── editor/view-editor.tsx             # modify
web/src/features/entities/             # modify — outlook summary (D7)
web/src/pages/entity-detail-page.tsx   # modify (D7)
web/.storybook/fixtures.ts             # modify — outlook Entity and card example
configs/scripted.simulator.yaml        # modify — an outlook Entity for live checks
docs/reference/units.md                # modify — outlook projection
docs/reference/dashboards.md           # modify — Outlook card
docs/reference/adapter-functions.md    # modify — drop the AccuWeather Function
docs/guides/accuweather.md             # modify — outlook Entity; Function removed
DESIGN.md                              # modify — Outlook card (D6)
GLOSSARY.md                            # modify — Outlook term
```

Ownership follows the existing module split:

- `entitytypes/outlook` owns the type's semantic rules. The generator owns only the call to them.
- `internal/modules/devices` owns the projection.
- `internal/modules/dashboards` owns card validation against support.
- The web card owns presentation and never converts units.

The glossary gains one entry (D3), placed after **Forecast**:

> **Outlook**: A daily Forecast of banded series. Each series declares a scale, and each day gives predicted values for any of them. It records predictions, not conditions; a later Observation replaces the snapshot.

## Acceptance criteria

- [ ] **A1:** A manifest with `validation_package` generates `ValidateSupport` and `ValidateState` that call the package after the existing rules. A manifest that names a missing package fails `entitytypegen` with an error naming it. Types without the key generate byte-identical output.
- [ ] **A2:** The type's examples accept a valid allergy outlook and a valid continuous-scale (AQI) outlook. They reject each of these: a duplicate series key, a fractional category value, a value out of range, an undeclared value key, a detail for a series without a detail, decreasing dates, 9 periods, 9 series, a standard scale on the wrong unit, and a mismatched kind and unit pair.
- [ ] **A3:** The SDK facade's `NewEntityDescriptor` and `NewObservation` reject the same invalid support and State that Core registration and ingestion reject.
- [ ] **A4:** For a stored outlook, the HTTP detail read, the collection read, and MCP `get_entity` return household values and metadata under `/periods/<i>/values/<key>` and `/periods/<i>/details/<key>`. Each value carries its resolved scale with band starts in the display unit. Absent cells have no metadata. Canonical reads keep canonical values. An Entity without State returns empty metadata.
- [ ] **A5:** The scripted simulator registers and publishes an outlook Entity, and starter-question context names the type "daily outlook", never the raw type ID.
- [ ] **A6:** After a successful poll, the AccuWeather Adapter's **Allergy outlook** Entity holds every decoded day, up to 5. Each valid level appears under `values` and each valid count under `details`, keyed `tree_pollen`, `grass_pollen`, `ragweed_pollen`, `mold`, and `air_quality`. Invalid items are absent, not zero. The Adapter reports the Entity available. The poll makes exactly one forecast request, as it does today.
- [ ] **A7:** A failed provider request leaves the outlook's last State in place and publishes nothing, matching the level Entities.
- [ ] **A8:** The AccuWeather Adapter registers no Adapter Functions, and its process starts no Function server. `docs/guides/accuweather.md` and `docs/reference/adapter-functions.md` no longer mention `get_allergy_forecast`.
- [ ] **A9:** Present and save accept an Outlook bound to a `hearth.dailyoutlook/v1` root, with optional `series` and `periods`. They reject another Entity type, a nonempty `field`, a series key missing from support, duplicate series keys, and `periods` outside 3–8. Each rejection returns `invalid_definition` or `invalid_arguments` as documented.
- [ ] **A10:** `compose_view` composes an Outlook from `entity_id` and optional `series` and `periods`. `set_forecast_periods` changes an Outlook's periods and enforces 3–8.
- [ ] **A11:** `useOutlook` returns series in support order, cells with their quantities, and absent cells as absent. It fails with a request error when a present cell lacks metadata.
- [ ] **A12:** The card renders the O1 layout from Core-delivered values without unit conversion. It meets every rule under "Card behavior": words with every tone, the tooltip and keyboard reading, absent and past-day handling, a fixed height for a given width and row count, sideways scrolling, dimming, and the afterglow.
- [ ] **A13:** Storybook has stories for the allergy outlook, an AQI and UV outlook (continuous scales), a partial outlook with absent cells, never observed, and unavailable. The catalog story-fixture test passes. `DESIGN.md` and `docs/reference/dashboards.md` describe the card.
- [ ] **A14:** Entity detail and history show an outlook as a dated summary, such as "5 days · worst: Ragweed Extreme, Thu", not raw JSON.

## Validation plan

| Acceptance | Check | Expected result | How to run | Prerequisites |
| --- | --- | --- | --- | --- |
| A1 | Generator unit tests for hook rendering and a missing package; regenerate the whole tree | Tests pass; no diff in other types' `zz_generated_*` | `GO_PACKAGES='./internal/cmd/entitytypegen' mise run test`, then `mise run --skip-deps generate` and `git diff --stat` | None |
| A2, A3 | Generated conformance tests from `examples.json`; `entitytypes/outlook` unit tests; SDK facade tests | Every listed case is accepted or rejected as stated | `GO_PACKAGES='./entitytypes/... ./sdk/adapter/dailyoutlookv1' mise run test` | D1 on the branch |
| A4 | `quantity_outlook_test.go` for US and metric units, canonical units, absent cells, and no State; e2e HTTP and MCP reads | Metadata paths, scale band starts, and values match | `GO_PACKAGES='./internal/modules/devices ./internal/app/hearthd' mise run test -- -tags=integration,e2e` | None |
| A5 | Scripted registry test; starter prompt test; live simulator read of the outlook Entity | The outlook registers; the type words are "daily outlook" | `GO_PACKAGES='./internal/adapters/scripted ./internal/modules/agent' mise run test`; live: the `verify-hearth` skill after `mise run simulator-start` | Local NATS from the simulator task |
| A6, A7 | Adapter tests with recorded provider fixtures; journey e2e against production Core | The outlook State matches the fixture's 5 days; the failure path publishes nothing | `GO_PACKAGES='./internal/adapters/accuweather ./internal/app/accuweather ./cmd/hearth-adapter-accuweather' mise run test -- -tags=integration,e2e` | None |
| A8 | The journey e2e lists Adapter Functions; search the tree | No Functions; no mentions | Same command as A6; `rg get_allergy_forecast` prints nothing | None |
| A9, A10 | `view_outlook_card_test.go`, `edit_view_test.go`, compose catalog and compose tests; contract examples | Each accept and reject case holds | `GO_PACKAGES='./internal/modules/dashboards ./internal/modules/agent ./contracts/...' mise run test` | None |
| A11 | Vitest for `useOutlook` with fixture responses | Order, absence, and missing-metadata failure hold | `mise run web-check` | None |
| A12, A13 | Stories checked through the `hearth-storybook` MCP server; component tests for tooltip keys, past-day drop, and fixed height | Stories render at 320px and 560px with no height change across data | `mise run storybook-start`, then the MCP story checks; `mise run web-check` | The managed Storybook server |
| A14 | Component tests for the entity summary | The summary text replaces JSON | `mise run web-check` | None |
| All | Full validation before each PR | Passes; generated and formatting diffs reviewed | `mise run validate` with `GO_PACKAGES` unset; `mise run web-fix` then `mise run web-check` | Docker for the Mosquitto integration tests |
| A6 live (optional) | Run the companion with a real key against local Core; read `/v1/entities`; compare with AccuWeather's website | Levels match the website for 5 days | `docs/guides/accuweather.md`, "Verification" | An AccuWeather API key; cannot run in CI |

## Risks and mitigations

| Risk | Likelihood | Impact | Mitigation |
| --- | --- | --- | --- |
| The validation hook becomes a general escape hatch, and types start hiding rules in Go that belong in annotations. | Medium | Medium | The manifest schema description and `entitytypes/README.md` limit the hook to relations that rules and annotations cannot express. Review rejects other uses. `dailyoutlook/v1` is the only consumer. |
| Per-cell metadata repeats each series' scale in every cell (about 45 cells and 25 scales for AccuWeather), which enlarges detail reads. | High | Low | The A4 e2e test measures the detail-read size, and the PR records it. At the limit of 8 series × 8 days × 8 bands the estimate stays under about 60 KB. If that proves too large, a follow-up emits per-series metadata instead. |
| O1 stays open and blocks PR 2. | Medium | Medium | PR 1 delivers the Entity, so the Agent can answer outlook questions through `get_entity` before the card exists. D5's contract does not depend on layout, and a `style` key is additive. |
| The Agent loses fresh on-demand answers when the Function goes away. | Low | Low | The outlook is at most one poll interval old (1 hour by default), and AccuWeather issues daily forecasts. The Agent now spends no quota per question. |
| Outside AccuWeather's pollen coverage, every day reads Low, which looks like real data. | Medium | Low | The existing guide caveat (`docs/guides/accuweather.md`, "Entities") also covers the outlook. The Adapter does not try to detect this. |

## Trade-offs made

| Chose | Over | Because |
| --- | --- | --- |
| One general `dailyoutlook/v1` type | An AccuWeather-specific allergy type | The same shape serves AQI, UV, pollen, and heat-risk forecasts. The card stays free of provider words, and the bands come from support. |
| A manifest-named validation package | Extending the generator to annotate array items | The array extension touches the annotation schema, field derivation, indexed references, and Core field lookup. The hook is about 30 lines and keeps the SDK and Core in agreement. |
| A hand-written Core projection | Generated presentation | This matches `quantity_forecast.go`. Arrays are not State fields. |
| Series as an array in support | An object keyed by series key | An array keeps the declared order without an extra `order` field. The validation package checks key uniqueness. |
| Value maps keyed by series | Arrays aligned with the series index | Keys survive re-registration that adds, removes, or reorders series. Absent values stay absent. |
| `date` only | `date` plus `starts_at` | AccuWeather has no local midnight. The card needs only the date. |
| Removing `get_allergy_forecast` | Keeping it beside the Entity | You chose this, and confirmed it after 0.33.0 shipped the Function. The Entity answers the same question without a provider call. |
| Type `dailyoutlook` and card `Outlook` | `scaledforecast` or `bandforecast` | It pairs with `dailyforecast` and `Forecast` and leaves room for `hourlyoutlook`. The name describes the reader's question, not the mechanism. |

## Open questions

- [ ] **O1:** Which layout does the Outlook card ship with: the matrix (A), the day rows (B), or both as a `style` key? This blocks D6 only. → Owner: Michael, after another prototype round.

## Success metrics

- A household dashboard shows the next five days of pollen, mold, and air quality without the Agent calling the provider.
- A second Adapter, such as an AirNow AQI forecast or a UV outlook from Pirate Weather, can publish `dailyoutlook/v1` and appear in the same card without card or Core changes.
- AccuWeather calls per month stay at about 750 with the default hourly poll. The outlook adds none.
