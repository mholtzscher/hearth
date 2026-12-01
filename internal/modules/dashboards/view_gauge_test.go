package dashboards_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mholtzscher/hearth/internal/modules/dashboards"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

const (
	gaugeScaled   = "ent_01900000-0000-7000-8000-000000000b01"
	gaugeUnscaled = "ent_01900000-0000-7000-8000-000000000b02"
)

func gaugeReader() chartReader {
	entity := func(id, support string) devices.EntityWithState {
		return devices.EntityWithState{Entity: devices.Entity{
			ID: devices.EntityID(
				id,
			),
			TypeID:  devices.EntityTypeNumericsensorV1,
			Support: devices.EntitySupport(support),
		}}
	}
	return chartReader{
		gaugeScaled:   entity(gaugeScaled, gaugeSupport),
		gaugeUnscaled: entity(gaugeUnscaled, exampleSupport["hearth.numericsensor/v1"]),
	}
}

func gaugeDefinition(t *testing.T, card string) dashboards.Definition {
	t.Helper()
	definition, err := dashboards.ParseDefinition(json.RawMessage(
		`{"schema_version":1,"catalog_version":"hearth.dashboard/v1","title":"T","spec":{"root":"c","elements":{"c":` + card + `}}}`,
	))
	require.NoError(t, err)
	return definition
}

func gaugeSource(id string) string {
	return `{"kind":"entity-state","entity_id":"` + id + `","entity_type":"hearth.numericsensor/v1"}`
}

// A numeric sensor can declare a scale, but only an Entity whose support does
// has one to draw; presenting or saving the view checks the Entity itself.
func TestGaugeNeedsAnEntityThatDeclaresAScale(t *testing.T) {
	t.Parallel()
	reader := gaugeReader()
	service := dashboards.NewService(nil, reader, reader)

	_, err := service.PresentView(t.Context(), gaugeDefinition(t,
		`{"type":"Gauge","props":{"source":`+gaugeSource(gaugeScaled)+`}}`))
	require.NoError(t, err)

	_, err = service.PresentView(t.Context(), gaugeDefinition(t,
		`{"type":"Gauge","props":{"source":`+gaugeSource(gaugeUnscaled)+`}}`))
	var rejected dashboards.DefinitionError
	require.ErrorAs(t, err, &rejected)
	require.Equal(t, "the Entity declares no scale", rejected.Reason)

	_, err = service.PresentView(t.Context(), gaugeDefinition(t,
		`{"type":"GaugeList","props":{"title":"T","rows":[{"source":`+gaugeSource(gaugeScaled)+
			`},{"source":`+gaugeSource(gaugeUnscaled)+`}]}}`))
	require.ErrorAs(t, err, &rejected)
	require.Equal(t, "the Entity declares no scale", rejected.Reason)
}

func TestComposeGaugeCards(t *testing.T) {
	t.Parallel()
	reader := gaugeReader()
	var input dashboards.ComposeViewInput
	require.NoError(t, json.Unmarshal([]byte(`{"title":"Allergies","layout":{"type":"Stack","gap":"small","children":[`+
		`{"type":"Gauge","entity_id":"`+gaugeScaled+`","label":"Tree pollen"},`+
		`{"type":"GaugeList","title":"Pollen","rows":[{"entity_id":"`+gaugeScaled+`","label":"Tree"},`+
		`{"entity_id":"`+gaugeScaled+`","field":""}]}]}}`), &input))
	_, err := dashboards.NewService(nil, reader, reader).ComposeView(t.Context(), input)
	var rejected dashboards.DefinitionError
	require.ErrorAs(t, err, &rejected)
	require.Equal(t, "a GaugeList shows each Entity field once", rejected.Reason)

	require.NoError(t, json.Unmarshal([]byte(`{"title":"Allergies","layout":{"type":"Gauge","entity_id":"`+
		gaugeScaled+`","label":"Tree pollen"}}`), &input))
	artifact, err := dashboards.NewService(nil, reader, reader).ComposeView(t.Context(), input)
	require.NoError(t, err)
	require.Contains(t, string(artifact.Definition), `"type":"Gauge"`)
}
