package dashboards_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mholtzscher/hearth/internal/modules/dashboards"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

const (
	outlookEntityID = "ent_01900000-0000-7000-8000-000000000301"
	outlookSupport  = `{"state":{"series":[{"key":"tree_pollen"},{"key":"ragweed_pollen"},{"key":"air_quality"}]},"operations":{}}`
)

func outlookCard(props string) string {
	return `{"type":"Outlook","props":{"source":{"kind":"entity-state","entity_id":"` + outlookEntityID +
		`","entity_type":"hearth.dailyoutlook/v1"}` + props + `}}`
}

func outlookReader(typ devices.EntityTypeID) chartReader {
	return chartReader{outlookEntityID: {Entity: devices.Entity{
		ID: outlookEntityID, TypeID: typ, Support: devices.EntitySupport(outlookSupport),
	}}}
}

// TestOutlookValidationOnPresentAndSave checks the Outlook's source type and
// that each named series is declared by the Entity's support.
func TestOutlookValidationOnPresentAndSave(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, props string
		reader      dashboards.EntityReader
		valid       bool
	}{
		{"every series", ``, outlookReader(devices.EntityTypeDailyoutlookV1), true},
		{"chosen series and days", `,"series":["ragweed_pollen","tree_pollen"],"periods":3`, outlookReader(devices.EntityTypeDailyoutlookV1), true},
		{"undeclared series", `,"series":["mold"]`, outlookReader(devices.EntityTypeDailyoutlookV1), false},
		{"wrong type", ``, outlookReader(devices.EntityTypeDailyforecastV1), false},
		{"missing", ``, entityReader{err: devices.ErrEntityNotFound}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			definition := cardDefinition(t, outlookCard(tc.props))
			service := dashboards.NewService(&bindingWriteRecorder{}, tc.reader, nil)
			_, presentErr := service.PresentView(context.Background(), definition)
			_, createErr := service.CreateDashboard(context.Background(), definition)
			if tc.valid {
				require.NoError(t, presentErr)
				require.NoError(t, createErr)
				return
			}
			require.ErrorIs(t, presentErr, dashboards.ErrInvalidDefinition)
			require.ErrorIs(t, createErr, dashboards.ErrInvalidDefinition)
		})
	}
}

func TestOutlookRejectsMalformedBindings(t *testing.T) {
	t.Parallel()
	for name, card := range map[string]string{
		"field": `{"type":"Outlook","props":{"source":{"kind":"entity-state","entity_id":"` + outlookEntityID +
			`","entity_type":"hearth.dailyoutlook/v1","field":"/periods"}}}`,
		"repeated series": outlookCard(`,"series":["tree_pollen","tree_pollen"]`),
		"forecast type": `{"type":"Outlook","props":{"source":{"kind":"entity-state","entity_id":"` + outlookEntityID +
			`","entity_type":"hearth.dailyforecast/v1"}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			raw := json.RawMessage(
				`{"schema_version":1,"catalog_version":"hearth.dashboard/v1","title":"Outlook","spec":{"root":"card","elements":{"card":` + card + `}}}`,
			)
			_, err := dashboards.ParseDefinition(raw)
			require.ErrorIs(t, err, dashboards.ErrInvalidDefinition)
		})
	}
}

func TestEditViewSetsOutlookDays(t *testing.T) {
	t.Parallel()
	raw := json.RawMessage(
		`{"schema_version":1,"catalog_version":"hearth.dashboard/v1","title":"Allergies","spec":{"root":"card","elements":{"card":` +
			outlookCard(
				`,"periods":5`,
			) + `}}}`,
	)
	selected, err := dashboards.ParseDefinition(raw)
	require.NoError(t, err)
	service := dashboards.NewService(&bindingWriteRecorder{}, outlookReader(devices.EntityTypeDailyoutlookV1), nil)
	artifact, err := service.EditView(t.Context(), selected,
		parseViewChanges(t, `[{"op":"set_forecast_periods","card_id":"card","periods":3}]`))
	require.NoError(t, err)
	require.Contains(t, string(artifact.Definition), `"periods":3`)
	_, err = service.EditView(t.Context(), selected,
		parseViewChanges(t, `[{"op":"set_forecast_periods","card_id":"card","periods":12}]`))
	require.ErrorContains(t, err, "outlooks show 3 to 8 days")
}
