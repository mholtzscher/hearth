package dashboards_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	viewsv1 "github.com/mholtzscher/hearth/contracts/views/v1"
	"github.com/mholtzscher/hearth/internal/modules/dashboards"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// exampleSupport holds one admitted stored Support shape per numeric Entity
// type referenced by the shared examples.
//
//nolint:gochecknoglobals // Immutable test fixture keyed by Entity type.
var exampleSupport = map[string]string{
	"hearth.temperature/v1":      `{"state":{},"operations":{}}`,
	"hearth.dailyoutlook/v1":     `{"state":{"series":[{"key":"tree_pollen"},{"key":"ragweed_pollen"},{"key":"air_quality"}]},"operations":{}}`,
	"hearth.relativehumidity/v1": `{"state":{},"operations":{}}`,
	"hearth.pressure/v1":         `{"state":{},"operations":{}}`,
	"hearth.speed/v1":            `{"state":{},"operations":{}}`,
	"hearth.numericsensor/v1":    `{"state":{"minimum":0,"maximum":100,"unit":"%RH"},"operations":{}}`,
	"hearth.brightness/v1":       `{"state":{},"operations":{"set":{}}}`,
	"hearth.colorhs/v1":          `{"state":{},"operations":{"set":{}}}`,
	"hearth.colorrgb/v1":         `{"state":{},"operations":{"set":{}}}`,
	"hearth.colorxy/v1":          `{"state":{},"operations":{"set":{}}}`,
	"hearth.colortemp/v1":        `{"state":{"minimum":153,"maximum":500},"operations":{"set":{"step":1}}}`,
	"hearth.numericsetting/v1":   `{"state":{"minimum":0,"maximum":100,"choices":[]},"operations":{"set":{}}}`,
	"hearth.binarysensor/v1":     `{"state":{},"operations":{}}`,
	"hearth.textsensor/v1":       `{"state":{},"operations":{}}`,
	"hearth.power/v1":            `{"state":{},"operations":{"set":{}}}`,
	"hearth.colormode/v1":        `{"state":{},"operations":{"set":{}}}`,
	"hearth.enumsetting/v1":      `{"state":{"choices":["Auto"]},"operations":{"set":{}}}`,
	"hearth.thermostat/v1":       `{"state":{"modes":["off","heat"],"fan_modes":[],"temperature_minimum":5000,"temperature_maximum":35000,"humidity_minimum":0,"humidity_maximum":100},"operations":{"set_mode":{},"set_target":{}}}`,
	"hearth.mediaplayer/v1":      `{"state":{},"operations":{"set_playback":{"states":["idle","playing","paused"]},"set_volume":{},"set_muted":{},"next_track":{},"previous_track":{},"seek":{}}}`,
}

// exampleSensorUnits gives the weather example's numeric sensors the stored
// units their slots require; other numeric sensors use exampleSupport.
//
//nolint:gochecknoglobals // Immutable test fixture keyed by Entity ID.
var exampleSensorUnits = map[string]string{
	"ent_01900000-0000-7000-8000-000000000104": "deg",
	"ent_01900000-0000-7000-8000-000000000105": "mm/h",
	"ent_01900000-0000-7000-8000-000000000106": "mm",
	"ent_01900000-0000-7000-8000-000000000107": "mm",
	"ent_01900000-0000-7000-8000-000000000108": "mm",
	"ent_01900000-0000-7000-8000-000000000109": "mm",
	"ent_01900000-0000-7000-8000-000000000110": "mm",
	"ent_01900000-0000-7000-8000-000000000302": "µg/m³",
	"ent_01900000-0000-7000-8000-000000000303": "%",
}

// exampleScaled gives the gauge examples' numeric sensors a category scale, as
// the AccuWeather pollen levels declare one.
//
//nolint:gochecknoglobals // Immutable test fixture keyed by Entity ID.
var exampleScaled = map[string]bool{
	"ent_01900000-0000-7000-8000-000000000501": true,
	"ent_01900000-0000-7000-8000-000000000502": true,
	"ent_01900000-0000-7000-8000-000000000503": true,
}

// exampleChoices gives the air purifier example's enum settings the choices
// their roles require; other enum settings use exampleSupport.
//
//nolint:gochecknoglobals // Immutable test fixture keyed by Entity ID.
var exampleChoices = map[string]string{
	"ent_01900000-0000-7000-8000-000000000304": `["manual","auto","sleep"]`,
	"ent_01900000-0000-7000-8000-000000000305": `["1","2","3","4"]`,
}

// gaugeSupport is a numeric sensor that declares a five-level category scale.
const gaugeSupport = `{"state":{"minimum":1,"maximum":5,"unit":"1","scale":{"kind":"category","bands":[{"from":1,"words":"Low","concern":"normal"},{"from":2,"words":"Moderate","concern":"elevated"},{"from":3,"words":"High","concern":"elevated"},{"from":4,"words":"Very high","concern":"high"},{"from":5,"words":"Extreme","concern":"high"}]}},"operations":{}}`

// exampleEntitySupport is the stored Support for one example Entity.
func exampleEntitySupport(id, entityType string) string {
	if exampleScaled[id] {
		return gaugeSupport
	}
	if unit, ok := exampleSensorUnits[id]; ok {
		return `{"state":{"minimum":0,"maximum":10000,"unit":"` + unit + `"},"operations":{}}`
	}
	if choices, ok := exampleChoices[id]; ok {
		return `{"state":{"choices":` + choices + `},"operations":{"set":{}}}`
	}
	return exampleSupport[entityType]
}

// exampleEntities supplies every Entity a definition references, wherever its
// binding sits, with matching type and a supported stored envelope.
// Never-observed and disabled Entities stay valid.
func exampleEntities(definition json.RawMessage) chartReader {
	result := chartReader{}
	var tree any
	if err := json.Unmarshal(definition, &tree); err != nil {
		return result
	}
	var visit func(node any)
	visit = func(node any) {
		switch value := node.(type) {
		case map[string]any:
			id, _ := value["entity_id"].(string)
			entityType, _ := value["entity_type"].(string)
			if id != "" && entityType != "" {
				support := exampleEntitySupport(id, entityType)
				result[devices.EntityID(id)] = devices.EntityWithState{Entity: devices.Entity{
					ID: devices.EntityID(
						id,
					),
					TypeID:  devices.EntityTypeID(entityType),
					Support: devices.EntitySupport(support),
				}}
			}
			for _, child := range value {
				visit(child)
			}
		case []any:
			for _, child := range value {
				visit(child)
			}
		}
	}
	visit(tree)
	return result
}

func (r chartReader) GetDevice(_ context.Context, params devices.GetDeviceParams) (devices.DeviceAggregate, error) {
	return devices.DeviceAggregate{Device: devices.Device{ID: params.ID}}, nil
}

func TestSharedExamples(t *testing.T) {
	t.Parallel()
	var examples []struct {
		Name       string          `json:"name"`
		Valid      bool            `json:"valid"`
		Definition json.RawMessage `json:"definition"`
	}
	if err := json.Unmarshal(viewsv1.Examples, &examples); err != nil {
		t.Fatal(err)
	}
	for _, example := range examples {
		t.Run(example.Name, func(t *testing.T) {
			t.Parallel()
			d, err := dashboards.ParseDefinition(example.Definition)
			if (err == nil) != example.Valid {
				t.Fatalf("valid=%v err=%v", example.Valid, err)
			}
			if example.Valid {
				reader := exampleEntities(example.Definition)
				if _, presentErr := dashboards.NewService(nil, reader, reader).
					PresentView(context.Background(), d); presentErr != nil {
					t.Fatal(presentErr)
				}
			}
			if _, readErr := dashboards.ReadDefinition(example.Definition); readErr != nil {
				t.Fatalf("recoverable: %v", readErr)
			}
		})
	}
}

// An author repairs a rejected view only from its reason, so every rejection
// must name the rule it violated. Schema details can quote submitted values,
// so schema failures share one fixed reason.
func TestRejectedExamplesNameTheViolatedRule(t *testing.T) {
	t.Parallel()
	const (
		schema   = "does not match the view schema"
		graph    = "root and every child must name an existing element, each used once, at most 8 levels deep"
		series   = "a TimeSeries charts distinct Entity fields in one unit over one window"
		kind     = "Metric and TimeSeries need a numeric field; State and StateTimeline need a yes/no or text field"
		rowTwice = "a StateTimeline shows each Entity field once"
		weekBool = "WeekPattern needs a yes/no field"
		noField  = "the field is not a State field of the entity_type"
		tooMany  = "a view references at most 16 distinct Entities and Devices"
		noRange  = "range needs a numeric field that declares bounds"
		boolWord = "words need a yes/no field"
		orphan   = "every element must be reachable from root"

		gaugeScale = "Gauge and GaugeList need a numeric field whose Entity type can declare a scale"
	)
	want := map[string]string{
		"forecast-hourly-too-few":          schema,
		"forecast-daily-too-many":          schema,
		"forecast-field":                   schema,
		"forecast-wrong-type":              schema,
		"outlook-too-few":                  schema,
		"outlook-too-many":                 schema,
		"outlook-duplicate-series":         "an Outlook shows each series once",
		"outlook-bad-series-key":           schema,
		"outlook-field":                    schema,
		"outlook-wrong-type":               schema,
		"outside-now-wrong-type":           schema,
		"rain-total-field":                 schema,
		"wind-unknown-slot":                schema,
		"wind-invalid-trend":               schema,
		"toggle-tile-binary-sensor":        schema,
		"toggle-tile-boolean-metric":       "ToggleTile metrics and details need numeric State fields",
		"toggle-list-duplicate-row":        "a ToggleList shows each power Entity once",
		"toggle-list-empty":                schema,
		"range-without-bounds":             noRange,
		"words-on-text":                    boolWord,
		"reject-boolean-field":             kind,
		"reject-string-field":              kind,
		"reject-missing-field":             noField,
		"reject-object-root":               noField,
		"reject-mixed-fields":              series,
		"unknown-component":                schema,
		"unsupported-major":                schema,
		"unknown-property":                 schema,
		"action":                           schema,
		"unreachable":                      orphan,
		"missing-child":                    graph,
		"cycle":                            graph,
		"shared-child":                     graph,
		"depth-nine":                       graph,
		"unknown-binding":                  schema,
		"dynamic-prop":                     schema,
		"oversized-title":                  schema,
		"invalid-entity-id":                schema,
		"duplicate-series":                 series,
		"mixed-series-window":              series,
		"too-many-entity-references":       tooMany,
		"mixed-series-type":                series,
		"unreadable-entity-type":           schema,
		"legacy-display-rejected-on-write": schema,
		"timeline-numeric-row":             kind,
		"timeline-duplicate-row":           rowTwice,
		"timeline-words-on-text":           boolWord,
		"timeline-unknown-style":           schema,
		"week-pattern-text-field":          weekBool,
		"week-pattern-window":              schema,
		"air-purifier-duplicate-role":      "each AirPurifier role must name a different Entity",
		"air-purifier-missing-pm25":        schema,
		"air-purifier-unknown-layout":      schema,
		"air-purifier-mode-wrong-type":     schema,
		"air-purifier-filter-humidity":     schema,
		"cover-wrong-type":                 schema,
		"cover-field":                      schema,
		"cover-unknown-layout":             schema,
		"thermostat-wrong-entity-type":     schema,
		"thermostat-field":                 schema,
		"thermostat-unknown-prop":          schema,
		"thermostat-missing-source":        schema,
		"media-player-wrong-entity-type":   schema,
		"media-player-field":               schema,
		"media-player-unknown-layout":      schema,
		"media-player-missing-source":      schema,
		"ranking-one-row":                  schema,
		"ranking-duplicate-field":          "a Ranking compares distinct Entity fields in one unit",
		"ranking-mixed-units":              "a Ranking compares distinct Entity fields in one unit",
		"time-series-compare-two-series":   "compare needs exactly one series over a 24h window",
		"time-series-compare-window":       "compare needs exactly one series over a 24h window",
		"time-in-range-descending":         "TimeInRange thresholds must be finite and strictly ascending",
		"time-in-range-equal-thresholds":   "TimeInRange thresholds must be finite and strictly ascending",
		"time-in-range-three-thresholds":   schema,
		"period-totals-text-field":         "PeriodTotals needs a yes/no field",
		"period-totals-numeric-field":      schema,
		"week-grid-boolean-field":          schema,
		"gauge-no-scale-field":             gaugeScale,
		"gauge-non-numeric-entity":         schema,
		"gauge-unknown-prop":               schema,
		"gauge-list-one-row":               schema,
		"gauge-list-duplicate-row":         "a GaugeList shows each Entity field once",
	}
	var examples []struct {
		Name       string          `json:"name"`
		Valid      bool            `json:"valid"`
		Definition json.RawMessage `json:"definition"`
	}
	if err := json.Unmarshal(viewsv1.Examples, &examples); err != nil {
		t.Fatal(err)
	}
	for _, example := range examples {
		if example.Valid {
			continue
		}
		t.Run(example.Name, func(t *testing.T) {
			t.Parallel()
			reason, listed := want[example.Name]
			if !listed {
				t.Fatal("rejected example has no expected reason")
			}
			_, err := dashboards.ParseDefinition(example.Definition)
			var rejected dashboards.DefinitionError
			if !errors.As(err, &rejected) || !errors.Is(err, dashboards.ErrInvalidDefinition) {
				t.Fatalf("error = %v, want a DefinitionError", err)
			}
			if rejected.Reason != reason || err.Error() != "invalid view definition: "+reason {
				t.Fatalf("error = %q, want reason %q", err, reason)
			}
		})
	}
}

func TestPresentationNamesMissingEntity(t *testing.T) {
	t.Parallel()
	d, err := dashboards.ParseDefinition(json.RawMessage(
		`{"schema_version":1,"catalog_version":"hearth.dashboard/v1","title":"T","spec":{"root":"m","elements":{"m":{"type":"Metric","props":{"source":{"kind":"entity-state","entity_id":"ent_01900000-0000-7000-8000-000000000000","entity_type":"hearth.temperature/v1"}}}}}}`,
	))
	if err != nil {
		t.Fatal(err)
	}
	missing := entityReader{err: devices.ErrEntityNotFound}
	_, err = dashboards.NewService(nil, missing, nil).PresentView(context.Background(), d)
	var rejected dashboards.DefinitionError
	if !errors.As(err, &rejected) || rejected.Reason != "an entity_id names no Entity" {
		t.Fatalf("error = %v, want the missing-Entity reason", err)
	}
}

func TestReadDefinitionChecksEnvelopeButPreservesInvalidGraph(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{
		`{"schema_version":1,"catalog_version":"future","title":123,"spec":{}}`,
		`{"schema_version":"1","catalog_version":"future","title":"x","spec":{}}`,
		`{"schema_version":1,"catalog_version":{},"title":"x","spec":{}}`,
	} {
		if _, err := dashboards.ReadDefinition(json.RawMessage(raw)); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	raw := json.RawMessage(`{"schema_version":2,"catalog_version":"future","title":"Future","spec":[],"future":true}`)
	got, err := dashboards.ReadDefinition(raw)
	if err != nil || string(got) != string(raw) {
		t.Fatalf("read: %s %v", got, err)
	}
	if _, parseErr := dashboards.ParseDefinition(raw); parseErr == nil {
		t.Fatal("invalid graph accepted for writes")
	}
	oversize := json.RawMessage(
		`{"schema_version":1,"catalog_version":"x","title":"` + strings.Repeat(
			"x",
			dashboards.MaxDefinitionBytes,
		) + `","spec":{}}`,
	)
	if _, readErr := dashboards.ReadDefinition(oversize); readErr == nil {
		t.Fatal("oversize retained definition accepted")
	}
	if _, parseErr := dashboards.ParseDefinition(oversize); parseErr == nil {
		t.Fatal("oversize write accepted")
	}
}

func TestDefinitionSizeLimitWithOtherwiseValidUnicodeNodes(t *testing.T) {
	t.Parallel()
	var cases []struct {
		Name   string `json:"name"`
		Counts []int  `json:"counts"`
		Suffix string `json:"suffix"`
		Bytes  int    `json:"bytes"`
		Valid  bool   `json:"valid"`
	}
	if err := json.Unmarshal(viewsv1.SizeCases, &cases); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			t.Parallel()
			raw := noteDefinition(t, "🌡", tc.Counts, tc.Suffix)
			if len(raw) != tc.Bytes {
				t.Fatalf("UTF-8 bytes = %d, want %d", len(raw), tc.Bytes)
			}
			checkDefinitionSize(t, raw, tc.Valid)
		})
	}
}

func TestDefinitionSizeLimitAfterEscaping(t *testing.T) {
	t.Parallel()
	for _, suffix := range []string{"", "a"} {
		escaped := noteDefinition(t, "&", []int{500, 500, 500, 500, 500, 158}, suffix)
		if want := 16384 + len(suffix); len(escaped) != want {
			t.Fatalf("escaped bytes = %d, want %d", len(escaped), want)
		}
		// Submit literal ampersands so only normalization can exceed the limit.
		raw := bytes.ReplaceAll(escaped, []byte(`\u0026`), []byte("&"))
		if len(raw) >= dashboards.MaxDefinitionBytes {
			t.Fatalf("expected a short raw definition, got %d bytes", len(raw))
		}
		checkDefinitionSize(t, raw, suffix == "")

		got, err := dashboards.ReadDefinition(raw)
		if err != nil || !bytes.Equal(got, raw) {
			t.Fatalf("compatibility read did not preserve %d raw bytes: %v", len(raw), err)
		}
	}
}

func checkDefinitionSize(t *testing.T, raw json.RawMessage, valid bool) {
	t.Helper()
	_, err := dashboards.ParseDefinition(raw)
	if valid {
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	var rejected dashboards.DefinitionError
	if !errors.As(err, &rejected) || rejected.Reason != "a definition is at most 16 KiB" {
		t.Fatalf("parse error = %v, want size rejection", err)
	}
}

func noteDefinition(t *testing.T, text string, counts []int, suffix string) json.RawMessage {
	t.Helper()
	children := strings.Split("abcdefghi"[:len(counts)], "")
	elements := map[string]any{
		"root": map[string]any{"type": "Stack", "props": map[string]any{"gap": "small"}, "children": children},
	}
	for i, key := range children {
		note := strings.Repeat(text, counts[i])
		if i == len(children)-1 {
			note += suffix
		}
		elements[key] = map[string]any{"type": "Note", "props": map[string]any{"text": note}}
	}
	raw, err := json.Marshal(map[string]any{
		"schema_version":  1,
		"catalog_version": "hearth.dashboard/v1",
		"title":           "Size",
		"spec":            map[string]any{"root": "root", "elements": elements},
	})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestSharedReferenceLimitFixtureHasValidSixteenEntityControl(t *testing.T) {
	t.Parallel()
	var examples []struct {
		Name       string          `json:"name"`
		Definition json.RawMessage `json:"definition"`
	}
	if err := json.Unmarshal(viewsv1.Examples, &examples); err != nil {
		t.Fatal(err)
	}
	for _, example := range examples {
		if example.Name != "too-many-entity-references" {
			continue
		}
		var value map[string]any
		if err := json.Unmarshal(example.Definition, &value); err != nil {
			t.Fatal(err)
		}
		elements := value["spec"].(map[string]any)["elements"].(map[string]any)
		delete(elements, "c")
		elements["r"].(map[string]any)["children"] = []string{"a", "b"}
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if _, parseErr := dashboards.ParseDefinition(raw); parseErr != nil {
			t.Fatalf("16-reference control: %v", parseErr)
		}
		return
	}
	t.Fatal("missing shared reference fixture")
}
