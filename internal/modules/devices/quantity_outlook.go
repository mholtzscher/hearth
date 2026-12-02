package devices

import (
	"encoding/json"
	"fmt"
	"strconv"
)

// outlookQuantity is one series value or detail as support declares it.
type outlookQuantity struct {
	Unit         string  `json:"unit"`
	QuantityKind string  `json:"quantity_kind"`
	Minimum      float64 `json:"minimum"`
	Maximum      float64 `json:"maximum"`
}

type outlookSeries struct {
	outlookQuantity

	Key    string           `json:"key"`
	Scale  json.RawMessage  `json:"scale"`
	Detail *outlookQuantity `json:"detail"`
}

// outlookPeriod mirrors the closed period schema. Cells stay raw, so a
// canonical token survives unless the read converts it.
type outlookPeriod struct {
	Date    string                     `json:"date"`
	Values  map[string]json.RawMessage `json:"values"`
	Details map[string]json.RawMessage `json:"details,omitempty"`
}

// outlook projects each present value and detail of a daily outlook. Series
// declare fixed units, kinds, and ranges in support rather than through State
// annotations, because period arrays are not State fields. Metadata uses
// concrete pointers: /periods/<i>/values/<key> carries the series' resolved
// scale in the read unit, and /periods/<i>/details/<key> carries none.
// Canonical reads keep canonical values and return the same metadata paths.
func (presenter *Presenter) outlook(
	view EntityWithState,
	units ReadUnits,
) (EntityWithState, map[string]QuantityMetadata, error) {
	metadata := make(map[string]QuantityMetadata)
	if view.State == nil {
		return view, metadata, nil
	}
	var support struct {
		State struct {
			Series []outlookSeries `json:"series"`
		} `json:"state"`
	}
	if err := json.Unmarshal(json.RawMessage(view.Entity.Support), &support); err != nil {
		return EntityWithState{}, nil, fmt.Errorf("decode outlook support: %w", err)
	}
	var snapshot struct {
		Periods []outlookPeriod `json:"periods"`
	}
	if err := json.Unmarshal(view.State.Value, &snapshot); err != nil {
		return EntityWithState{}, nil, err
	}
	for _, series := range support.State.Series {
		if err := presenter.projectOutlookSeries(series, snapshot.Periods, units, metadata); err != nil {
			return EntityWithState{}, nil, err
		}
	}
	if units == UnitsCanonical {
		return view, metadata, nil
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		return EntityWithState{}, nil, err
	}
	state := *view.State
	state.Value = encoded
	view.State = &state
	return view, metadata, nil
}

// projectOutlookSeries projects one series' values, then its details, across
// every period.
func (presenter *Presenter) projectOutlookSeries(
	series outlookSeries,
	periods []outlookPeriod,
	units ReadUnits,
	metadata map[string]QuantityMetadata,
) error {
	value, err := presenter.outlookField(series.outlookQuantity, series.Scale, units)
	if err != nil {
		return fmt.Errorf("project outlook series %q: %w", series.Key, err)
	}
	for index, period := range periods {
		path := "/periods/" + strconv.Itoa(index) + "/values/" + series.Key
		if err = projectOutlookCell(period.Values, series.Key, path, value, units, metadata); err != nil {
			return err
		}
	}
	if series.Detail == nil {
		return nil
	}
	detail, err := presenter.outlookField(*series.Detail, nil, units)
	if err != nil {
		return fmt.Errorf("project outlook series %q detail: %w", series.Key, err)
	}
	for index, period := range periods {
		path := "/periods/" + strconv.Itoa(index) + "/details/" + series.Key
		if err = projectOutlookCell(period.Details, series.Key, path, detail, units, metadata); err != nil {
			return err
		}
	}
	return nil
}

func (presenter *Presenter) outlookField(
	quantity outlookQuantity,
	scale json.RawMessage,
	units ReadUnits,
) (fieldPresentation, error) {
	presentation, err := presenter.field(NumericField{
		ValueType: NumericNumber,
		Unit:      FixedUnit{Code: quantity.Unit},
		Kind:      FixedKind{Code: quantity.QuantityKind},
		Range: &QuantityRange{
			Minimum: LiteralBound{Value: quantity.Minimum},
			Maximum: LiteralBound{Value: quantity.Maximum},
		},
	}, nil, units)
	if err != nil || len(scale) == 0 {
		return presentation, err
	}
	presentation.metadata.Scale, err = projectScale(scale, quantity.Unit, presentation.conversion)
	return presentation, err
}

// projectOutlookCell converts one present cell in place and records its
// metadata. An absent cell stays absent.
func projectOutlookCell(
	cells map[string]json.RawMessage,
	key, path string,
	presentation fieldPresentation,
	units ReadUnits,
	metadata map[string]QuantityMetadata,
) error {
	cell, present := cells[key]
	if !present {
		return nil
	}
	if units != UnitsCanonical {
		converted, err := presentation.number(cell)
		if err != nil {
			return fmt.Errorf("project outlook cell %s: %w", path, err)
		}
		cells[key] = converted
	}
	metadata[path] = presentation.metadata
	return nil
}
