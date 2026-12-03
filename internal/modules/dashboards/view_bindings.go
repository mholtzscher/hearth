package dashboards

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"

	"github.com/mholtzscher/hearth/internal/modules/devices"
)

type binding struct {
	Kind       string `json:"kind"`
	EntityID   string `json:"entity_id"`
	EntityType string `json:"entity_type"`
	DeviceID   string `json:"device_id"`
	Field      string `json:"field"`
	Window     string `json:"window"`
	Chart      string `json:"-"`
	ValueKind  string `json:"-"`
	WithRange  bool   `json:"-"`
	// WithScale requires a field that can declare a scale, and an Entity that does.
	WithScale bool `json:"-"`
	WithWords bool `json:"-"`
	// BooleanOnly rejects text fields: a WeekPattern measures time true.
	BooleanOnly bool `json:"-"`
	// BooleanReason is the fixed rejection when BooleanOnly is violated.
	BooleanReason string `json:"-"`
	// ChartReason is the fixed rejection when a chart's series disagree on unit.
	ChartReason string `json:"-"`
	// SameDeviceAs ties a reading or control to its card's power Entity.
	SameDeviceAs string `json:"-"`
	// SameDeviceReason is the fixed rejection when SameDeviceAs is violated.
	SameDeviceReason string `json:"-"`
	// RequiredUnit pins a numeric-sensor slot to one stored unit: the Entity
	// type alone cannot tell rain from wind direction, or PM2.5 from filter life.
	RequiredUnit string `json:"-"`
	// UnitReason is the fixed rejection when RequiredUnit is violated.
	UnitReason string `json:"-"`
	// Choices constrains an enum setting's support.state.choices.
	Choices choiceRule `json:"-"`
	// Series names the daily outlook series a card shows, each of which the
	// Entity's support must declare.
	Series []string `json:"-"`
}

const (
	seriesBindingKind = "entity-series"
	deviceBindingKind = "device"
	// numericValueKind marks a binding that reads a numeric field.
	numericValueKind = "numeric"
	// textValueKind marks a binding that reads a yes/no or text field.
	textValueKind        = "text"
	powerMetricValueKind = "power-metric"
	// forecastValueKind reads a whole forecast State, which has no scalar fields.
	forecastValueKind = "forecast"
	// outlookValueKind reads a whole daily outlook State and names series of its support.
	outlookValueKind = "outlook"
)

// collectBindings runs only after schema and graph validation. Extractors are
// registered per component; arbitrary properties are never interpreted as reads.
//
//nolint:gocognit // Binding limits and chart compatibility are checked together.
func collectBindings(raw json.RawMessage) ([]binding, error) {
	var graph viewGraph
	if err := json.Unmarshal(raw, &graph); err != nil {
		return nil, err
	}
	extractors := map[string]func(json.RawMessage) ([]binding, error){
		"Metric":          metricBindings,
		timeSeriesNode:    seriesBindings,
		"State":           stateBindings,
		"ReadingList":     listBindings,
		"Device":          deviceBindings,
		stateTimelineNode: timelineBindings,
		"WeekPattern":     weekPatternBindings,
		rankingNode:       rankingBindings,
		gaugeNode:         gaugeBindings,
		gaugeListNode:     gaugeListBindings,
		weekGridNode:      weekGridBindings,
		timeInRangeNode:   timeInRangeBindings,
		periodTotalsNode:  periodTotalsBindings,
		"ToggleTile":      toggleTileBindings,
		toggleListNode:    toggleListBindings,
		"OutsideNow":      outsideNowBindings,
		"Rain":            rainBindings,
		"Wind":            windBindings,
		"Pressure":        pressureBindings,
		forecastNode:      forecastBindings,
		outlookNode:       outlookBindings,
		"AirPurifier":     airPurifierBindings,
		"Cover":           coverBindings,
		"Thermostat":      thermostatBindings,
		"MediaPlayer":     mediaPlayerBindings,
	}
	var all []binding
	ids := map[string]bool{}
	for key, node := range graph.Elements {
		extract, ok := extractors[node.Type]
		if !ok {
			continue
		}
		bindings, err := extract(node.Props)
		if err != nil {
			return nil, err
		}
		// A chart has one axis; unit compatibility is checked against the Entities below.
		axis := chartAxis{identities: map[string]bool{}}
		rowIDs := map[string]bool{}
		for _, b := range bindings {
			if b.Kind == deviceBindingKind {
				if _, idErr := devices.ParseDeviceID(b.DeviceID); idErr != nil {
					return nil, invalidDefinition("device_id must be a canonical Device ID")
				}
				ids[b.DeviceID] = true
				all = append(all, b)
				continue
			}
			if fieldErr := validateBindingShape(b); fieldErr != nil {
				return nil, fieldErr
			}
			if _, idErr := devices.ParseEntityID(b.EntityID); idErr != nil {
				return nil, invalidDefinition("entity_id must be a canonical Entity ID")
			}
			ids[b.EntityID] = true
			if rule, charted := chartRules[node.Type]; charted {
				if chartErr := axis.add(&b, key, rule); chartErr != nil {
					return nil, chartErr
				}
			}
			if node.Type == stateTimelineNode {
				identity := b.EntityID + ":" + b.Field
				if rowIDs[identity] {
					return nil, invalidDefinition("a StateTimeline shows each Entity field once")
				}
				rowIDs[identity] = true
			}
			if node.Type == toggleListNode {
				if rowIDs[b.EntityID] {
					return nil, invalidDefinition("a ToggleList shows each power Entity once")
				}
				rowIDs[b.EntityID] = true
			}
			if node.Type == gaugeListNode {
				identity := b.EntityID + ":" + b.Field
				if rowIDs[identity] {
					return nil, invalidDefinition("a GaugeList shows each Entity field once")
				}
				rowIDs[identity] = true
			}
			all = append(all, b)
		}
	}
	if len(ids) > maxViewResources {
		return nil, invalidDefinition("a view references at most 16 distinct Entities and Devices")
	}
	return all, nil
}

// chartRule holds the fixed rejections of a card that draws several fields on
// one axis: one for a shape or static unit violation, one for a unit that only
// the Entities' support reveals.
type chartRule struct{ shape, unit string }

//nolint:gochecknoglobals // Immutable rejection reasons keyed by card type.
var chartRules = map[string]chartRule{
	timeSeriesNode: {
		shape: "a TimeSeries charts distinct Entity fields in one unit over one window",
		unit:  "a TimeSeries charts series that share one unit",
	},
	rankingNode: {
		shape: "a Ranking compares distinct Entity fields in one unit",
		unit:  "a Ranking compares readings that share one unit",
	},
}

// chartAxis tracks the fields one chart has drawn so far.
type chartAxis struct {
	identities   map[string]bool
	window, unit string
}

func (a *chartAxis) add(b *binding, key string, rule chartRule) error {
	identity := b.EntityID + ":" + b.Field
	unit := fixedUnit(b.EntityType, b.Field)
	if a.identities[identity] || (a.window != "" && a.window != b.Window) ||
		(a.unit != "" && unit != "" && a.unit != unit) {
		return invalidDefinition(rule.shape)
	}
	a.identities[identity], a.window = true, b.Window
	if unit != "" {
		a.unit = unit
	}
	b.Chart, b.ChartReason = key, rule.unit
	return nil
}

// fixedUnit returns the canonical unit a built-in numeric field declares
// itself. Generic sensors take theirs from the Entity's support, so they have
// none here and are compared against the Entity at present and save time.
func fixedUnit(entityType, path string) string {
	field, found := devices.BuiltinStateField(devices.EntityTypeID(entityType), path)
	if !found {
		return ""
	}
	numeric, isNumeric := field.Value.(devices.NumericField)
	if !isNumeric {
		return ""
	}
	fixed, _ := numeric.Unit.(devices.FixedUnit)
	return fixed.Code
}

func metricBindings(raw json.RawMessage) ([]binding, error) {
	var props struct {
		Source binding `json:"source"`
		Trend  string  `json:"trend"`
		Range  bool    `json:"range"`
	}
	if err := json.Unmarshal(raw, &props); err != nil {
		return nil, err
	}
	props.Source.ValueKind = numericValueKind
	props.Source.WithRange = props.Range
	result := []binding{props.Source}
	if props.Trend != "" {
		history := props.Source
		history.Kind, history.Window, history.WithRange = seriesBindingKind, props.Trend, false
		result = append(result, history)
	}
	return result, nil
}

func stateBindings(raw json.RawMessage) ([]binding, error) {
	var props struct {
		Source binding         `json:"source"`
		Words  json.RawMessage `json:"words"`
	}
	if err := json.Unmarshal(raw, &props); err != nil {
		return nil, err
	}
	props.Source.ValueKind, props.Source.WithWords = textValueKind, len(props.Words) > 0
	return []binding{props.Source}, nil
}

func listBindings(raw json.RawMessage) ([]binding, error) {
	var props struct {
		Rows []struct {
			Source binding         `json:"source"`
			Words  json.RawMessage `json:"words"`
		} `json:"rows"`
	}
	if err := json.Unmarshal(raw, &props); err != nil {
		return nil, err
	}
	result := make([]binding, 0, len(props.Rows))
	for _, row := range props.Rows {
		row.Source.WithWords = len(row.Words) > 0
		result = append(result, row.Source)
	}
	return result, nil
}

func timelineBindings(raw json.RawMessage) ([]binding, error) {
	var props struct {
		Rows []struct {
			Source binding         `json:"source"`
			Words  json.RawMessage `json:"words"`
		} `json:"rows"`
	}
	if err := json.Unmarshal(raw, &props); err != nil {
		return nil, err
	}
	result := make([]binding, 0, len(props.Rows))
	for _, row := range props.Rows {
		row.Source.ValueKind, row.Source.WithWords = textValueKind, len(row.Words) > 0
		result = append(result, row.Source)
	}
	return result, nil
}

func weekPatternBindings(raw json.RawMessage) ([]binding, error) {
	var props struct {
		Source binding         `json:"source"`
		Words  json.RawMessage `json:"words"`
	}
	if err := json.Unmarshal(raw, &props); err != nil {
		return nil, err
	}
	props.Source.ValueKind, props.Source.WithWords, props.Source.BooleanOnly = textValueKind, len(props.Words) > 0, true
	return []binding{props.Source}, nil
}

func deviceBindings(raw json.RawMessage) ([]binding, error) {
	var props struct {
		Device binding `json:"device"`
	}
	if err := json.Unmarshal(raw, &props); err != nil {
		return nil, err
	}
	return []binding{props.Device}, nil
}

const toggleTileSameDevice = "ToggleTile metrics and details must belong to the power Entity's Device"

func toggleTileBindings(raw json.RawMessage) ([]binding, error) {
	var props struct {
		Source binding `json:"source"`
		Metric *struct {
			Source binding `json:"source"`
			Window string  `json:"window"`
			Detail *struct {
				Source binding `json:"source"`
			} `json:"detail"`
		} `json:"metric"`
	}
	if err := json.Unmarshal(raw, &props); err != nil {
		return nil, err
	}
	props.Source.ValueKind = textValueKind
	result := []binding{props.Source}
	if props.Metric != nil {
		metric := props.Metric.Source
		metric.ValueKind, metric.SameDeviceAs = powerMetricValueKind, props.Source.EntityID
		metric.SameDeviceReason = toggleTileSameDevice
		history := metric
		history.Kind, history.Window = seriesBindingKind, props.Metric.Window
		result = append(result, metric, history)
		if props.Metric.Detail != nil {
			detail := props.Metric.Detail.Source
			detail.ValueKind, detail.SameDeviceAs = powerMetricValueKind, props.Source.EntityID
			detail.SameDeviceReason = toggleTileSameDevice
			result = append(result, detail)
		}
	}
	return result, nil
}

func toggleListBindings(raw json.RawMessage) ([]binding, error) {
	bindings, err := listBindings(raw)
	if err != nil {
		return nil, err
	}
	for i := range bindings {
		bindings[i].ValueKind = textValueKind
	}
	return bindings, nil
}

func validateFieldBinding(b binding) error {
	field, found := devices.BuiltinStateField(devices.EntityTypeID(b.EntityType), b.Field)
	if !found {
		return invalidDefinition("the field is not a State field of the entity_type")
	}
	numeric, isNumeric := field.Value.(devices.NumericField)
	_, isBoolean := field.Value.(devices.BooleanField)
	if b.ValueKind == powerMetricValueKind && !isNumeric {
		return invalidDefinition("ToggleTile metrics and details need numeric State fields")
	}
	if b.BooleanOnly && !isBoolean {
		if b.BooleanReason != "" {
			return invalidDefinition(b.BooleanReason)
		}
		return invalidDefinition("WeekPattern needs a yes/no field")
	}
	if ((b.ValueKind == numericValueKind || b.Kind == seriesBindingKind) && !isNumeric) ||
		(b.ValueKind == textValueKind && isNumeric) {
		return invalidDefinition(
			"Metric and TimeSeries need a numeric field; State and StateTimeline need a yes/no or text field",
		)
	}
	if b.WithWords && !isBoolean {
		return invalidDefinition("words need a yes/no field")
	}
	if b.WithRange && (!isNumeric || numeric.Range == nil) {
		return invalidDefinition("range needs a numeric field that declares bounds")
	}
	if b.WithScale && (!isNumeric || numeric.Scale == nil) {
		return invalidDefinition(gaugeScaleReason)
	}
	return nil
}

// gaugeScaleReason is the fixed rejection for a Gauge or GaugeList field that cannot declare a scale.
const gaugeScaleReason = "Gauge and GaugeList need a numeric field whose Entity type can declare a scale"

const compareWindow = "24h"

func seriesBindings(raw json.RawMessage) ([]binding, error) {
	var props struct {
		Series []struct {
			Source binding `json:"source"`
		} `json:"series"`
		Compare string `json:"compare"`
	}
	if err := json.Unmarshal(raw, &props); err != nil {
		return nil, err
	}
	result := make([]binding, 0, len(props.Series))
	for _, item := range props.Series {
		result = append(result, item.Source)
	}
	if props.Compare != "" && (len(result) != 1 || result[0].Window != compareWindow) {
		return nil, invalidDefinition("compare needs exactly one series over a 24h window")
	}
	return result, nil
}

func rankingBindings(raw json.RawMessage) ([]binding, error) {
	var props struct {
		Rows []struct {
			Source binding `json:"source"`
		} `json:"rows"`
	}
	if err := json.Unmarshal(raw, &props); err != nil {
		return nil, err
	}
	result := make([]binding, 0, len(props.Rows))
	for _, row := range props.Rows {
		row.Source.ValueKind = numericValueKind
		result = append(result, row.Source)
	}
	return result, nil
}

func gaugeBindings(raw json.RawMessage) ([]binding, error) {
	var props struct {
		Source binding `json:"source"`
	}
	if err := json.Unmarshal(raw, &props); err != nil {
		return nil, err
	}
	props.Source.ValueKind, props.Source.WithScale = numericValueKind, true
	return []binding{props.Source}, nil
}

func gaugeListBindings(raw json.RawMessage) ([]binding, error) {
	bindings, err := rankingBindings(raw)
	if err != nil {
		return nil, err
	}
	for i := range bindings {
		bindings[i].WithScale = true
	}
	return bindings, nil
}

func weekGridBindings(raw json.RawMessage) ([]binding, error) {
	var props struct {
		Source binding `json:"source"`
	}
	if err := json.Unmarshal(raw, &props); err != nil {
		return nil, err
	}
	props.Source.ValueKind = numericValueKind
	return []binding{props.Source}, nil
}

func timeInRangeBindings(raw json.RawMessage) ([]binding, error) {
	var props struct {
		Source     binding   `json:"source"`
		Thresholds []float64 `json:"thresholds"`
	}
	if err := json.Unmarshal(raw, &props); err != nil {
		return nil, invalidDefinition(thresholdsReason)
	}
	if !ascendingFinite(props.Thresholds) {
		return nil, invalidDefinition(thresholdsReason)
	}
	props.Source.ValueKind = numericValueKind
	return []binding{props.Source}, nil
}

const thresholdsReason = "TimeInRange thresholds must be finite and strictly ascending"

func ascendingFinite(values []float64) bool {
	for i, value := range values {
		if math.IsNaN(value) || math.IsInf(value, 0) || (i > 0 && value <= values[i-1]) {
			return false
		}
	}
	return true
}

func periodTotalsBindings(raw json.RawMessage) ([]binding, error) {
	var props struct {
		Source binding         `json:"source"`
		Words  json.RawMessage `json:"words"`
	}
	if err := json.Unmarshal(raw, &props); err != nil {
		return nil, err
	}
	props.Source.ValueKind, props.Source.WithWords, props.Source.BooleanOnly = textValueKind, len(props.Words) > 0, true
	props.Source.BooleanReason = "PeriodTotals needs a yes/no field"
	return []binding{props.Source}, nil
}

func validateBindingResources(
	ctx context.Context,
	reader EntityReader,
	deviceReader DeviceReader,
	bindings []binding,
) error {
	entityBindings := make([]binding, 0, len(bindings))
	checkedDevices := make(map[string]bool)
	for _, b := range bindings {
		if b.Kind == deviceBindingKind {
			if checkedDevices[b.DeviceID] {
				continue
			}
			if err := validateDeviceBinding(ctx, deviceReader, b.DeviceID); err != nil {
				return err
			}
			checkedDevices[b.DeviceID] = true
			continue
		}
		entityBindings = append(entityBindings, b)
	}
	return validateEntityBindings(ctx, reader, entityBindings)
}

func validateEntityBindings(ctx context.Context, reader EntityReader, bindings []binding) error {
	// Devices owns canonical field interpretation. Save/present validates it
	// against current Entities, independently of whether State has been observed.
	entities := make(map[devices.EntityID]devices.EntityWithState)
	axes := make(map[string]string)
	for _, b := range bindings {
		id := devices.EntityID(b.EntityID)
		entity, ok := entities[id]
		if !ok {
			if reader == nil {
				return fmt.Errorf("entity reader unavailable")
			}
			var err error
			entity, err = reader.GetEntity(ctx, id)
			if errors.Is(err, devices.ErrEntityNotFound) {
				return invalidDefinition("an entity_id names no Entity")
			}
			if err != nil {
				return err
			}
			entities[id] = entity
		}
		unit, err := bindingUnit(b, entity.Entity)
		if err != nil {
			return err
		}
		if b.Chart != "" {
			if previous, exists := axes[b.Chart]; exists && previous != unit {
				return invalidDefinition(b.ChartReason)
			}
			axes[b.Chart] = unit
		}
	}
	return validateSameDevice(bindings, entities)
}

// validateSameDevice keeps a card's readings and controls attached to the
// Device its power Entity controls.
func validateSameDevice(bindings []binding, entities map[devices.EntityID]devices.EntityWithState) error {
	for _, b := range bindings {
		if b.SameDeviceAs != "" &&
			entities[devices.EntityID(b.EntityID)].Entity.DeviceID != entities[devices.EntityID(b.SameDeviceAs)].Entity.DeviceID {
			return invalidDefinition(b.SameDeviceReason)
		}
	}
	return nil
}

func validateDeviceBinding(ctx context.Context, reader DeviceReader, id string) error {
	if reader == nil {
		return errors.New("device reader unavailable")
	}
	_, err := reader.GetDevice(ctx, devices.GetDeviceParams{ID: devices.DeviceID(id), EntityLimit: 1})
	if errors.Is(err, devices.ErrDeviceNotFound) {
		return invalidDefinition("a device_id names no Device")
	}
	return err
}

// bindingUnit validates the selected field against the stored Entity and returns
// its canonical axis unit.
func bindingUnit(b binding, entity devices.Entity) (string, error) {
	if string(entity.TypeID) != b.EntityType || (b.Kind != "entity-state" && b.Kind != seriesBindingKind) {
		return "", invalidDefinition("entity_type must match the Entity, with kind entity-state or entity-series")
	}
	if b.ValueKind == forecastValueKind {
		return "", nil
	}
	if b.ValueKind == outlookValueKind {
		return "", validateOutlookSeries(b.Series, json.RawMessage(entity.Support))
	}
	if err := validateChoices(b, json.RawMessage(entity.Support)); err != nil {
		return "", err
	}
	field, found := devices.BuiltinStateField(entity.TypeID, b.Field)
	if !found {
		return "", invalidDefinition("the field is not a State field of the Entity")
	}
	numeric, readable := field.Value.(devices.NumericField)
	if !readable {
		return "", nil
	}
	if b.WithRange {
		if _, err := devices.ResolveRange(numeric, json.RawMessage(entity.Support)); err != nil {
			return "", invalidDefinition("the Entity declares no usable range")
		}
	}
	if b.WithScale {
		if declared, err := devices.DeclaresScale(numeric, json.RawMessage(entity.Support)); err != nil || !declared {
			return "", invalidDefinition("the Entity declares no scale")
		}
	}
	quantity, err := devices.ResolveQuantity(numeric, json.RawMessage(entity.Support))
	if err != nil {
		return "", invalidDefinition("the Entity declares no usable unit")
	}
	if b.RequiredUnit != "" && quantity.Unit != b.RequiredUnit {
		return "", invalidDefinition(b.UnitReason)
	}
	return quantity.Unit, nil
}
