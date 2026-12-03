package dashboards

import (
	"encoding/json"
	"fmt"
	"slices"
)

const dailyOutlookType = "hearth.dailyoutlook/v1"

// outlookBindings reads an Outlook's source and the series it shows. Distinct
// series keys are checked here because the portable schema cannot say so.
func outlookBindings(raw json.RawMessage) ([]binding, error) {
	var props struct {
		Source binding  `json:"source"`
		Series []string `json:"series"`
	}
	if err := json.Unmarshal(raw, &props); err != nil {
		return nil, err
	}
	for index, key := range props.Series {
		if slices.Contains(props.Series[:index], key) {
			return nil, invalidDefinition("an Outlook shows each series once")
		}
	}
	props.Source.ValueKind = outlookValueKind
	props.Source.Series = props.Series
	return []binding{props.Source}, nil
}

// validateOutlookSeries rejects a series the Entity's support does not declare.
func validateOutlookSeries(keys []string, support json.RawMessage) error {
	if len(keys) == 0 {
		return nil
	}
	var decoded struct {
		State struct {
			Series []struct {
				Key string `json:"key"`
			} `json:"series"`
		} `json:"state"`
	}
	if err := json.Unmarshal(support, &decoded); err != nil {
		return fmt.Errorf("decode outlook support: %w", err)
	}
	declared := make([]string, 0, len(decoded.State.Series))
	for _, series := range decoded.State.Series {
		declared = append(declared, series.Key)
	}
	for _, key := range keys {
		if !slices.Contains(declared, key) {
			return invalidDefinition(fmt.Sprintf("Outlook series %q is not in this Entity's forecast", key))
		}
	}
	return nil
}
