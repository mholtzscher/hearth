package devices_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/mholtzscher/hearth/internal/modules/devices"
	"github.com/mholtzscher/hearth/sdk/adapter/numericsettingv1"
)

type observationExamples struct {
	Cases []struct {
		Name    string          `json:"name"`
		Support json.RawMessage `json:"support"`
		States  []struct {
			Value json.RawMessage `json:"value"`
			Valid bool            `json:"valid"`
		} `json:"states"`
	} `json:"cases"`
}

func TestClassifyObservationStateExamples(t *testing.T) {
	t.Parallel()
	catalog, err := devices.NewBuiltinTypeCatalog()
	require.NoError(t, err)
	paths, err := filepath.Glob("../../../sdk/entitytypes/*/entitytype.json")
	require.NoError(t, err)
	require.NotEmpty(t, paths)

	stateful := 0
	for _, path := range paths {
		var manifest struct {
			Type      devices.EntityTypeID `json:"type"`
			Stateless bool                 `json:"stateless"`
			Examples  string               `json:"examples"`
		}
		readObservationFixture(t, path, &manifest)
		if manifest.Stateless {
			continue
		}
		stateful++
		var examples observationExamples
		readObservationFixture(t, filepath.Join(filepath.Dir(path), manifest.Examples), &examples)
		require.NotEmpty(t, examples.Cases, path)
		for _, example := range examples.Cases {
			entity := devices.Entity{TypeID: manifest.Type, Support: devices.EntitySupport(example.Support)}
			require.NotEmpty(t, example.States, "%s/%s", path, example.Name)
			for i, state := range example.States {
				t.Run(fmt.Sprintf("%s/%s/%d", entity.TypeID, example.Name, i), func(t *testing.T) {
					t.Parallel()
					view := devices.EntityWithState{Entity: entity}
					value := devices.Value(state.Value)
					if !state.Valid {
						got, status, rejection, obsErr := devices.ClassifyObservation(catalog, view, value, nil)
						require.NoError(t, obsErr)
						require.Equal(t, devices.DispositionRejected, status)
						require.Equal(t, new(devices.RejectionInvalidValue), rejection)
						require.Nil(t, got)
						return
					}
					applied := requireAcceptedObservation(t, catalog, view, value, devices.DispositionApplied)
					view.State = &devices.State{Value: applied}
					requireAcceptedObservation(t, catalog, view, value, devices.DispositionUnchanged)
				})
			}
		}
	}
	require.Positive(t, stateful)
}

func TestClassifyObservationNumericSettingChanges(t *testing.T) {
	t.Parallel()
	catalog, err := devices.NewBuiltinTypeCatalog()
	require.NoError(t, err)
	var examples observationExamples
	readObservationFixture(t, "../../../sdk/entitytypes/numericsettingv1/examples.json", &examples)
	entity := devices.Entity{TypeID: devices.EntityTypeNumericsettingV1}
	for _, example := range examples.Cases {
		if example.Name == "startup-with-previous" {
			entity.Support = devices.EntitySupport(example.Support)
		}
	}
	require.NotEmpty(t, entity.Support)
	var support numericsettingv1.Support
	require.NoError(t, json.Unmarshal(entity.Support, &support))
	observation, err := numericsettingv1.NewObservation(numericsettingv1.ObservationInput{
		EntityID:          "ent_01890f47-7a6b-7c4d-8e9f-0123456789ab",
		AdapterReceivedAt: time.Unix(0, 0).UTC(),
		Support:           support,
		State:             numericsettingv1.State{Mode: "value", Value: new(250.5)},
	})
	require.NoError(t, err)
	require.JSONEq(t, `{"mode":"value","value":250.5}`, string(observation.Value))
	view := devices.EntityWithState{Entity: entity}
	value := devices.Value(observation.Value)
	applied := requireAcceptedObservation(t, catalog, view, value, devices.DispositionApplied)
	view.State = &devices.State{Value: applied}
	equivalent := devices.Value(`{"value":250.50,"mode":"value"}`)
	requireAcceptedObservation(t, catalog, view, equivalent, devices.DispositionUnchanged)
	previous := devices.Value(`{"mode":"choice","choice":"previous"}`)
	requireAcceptedObservation(t, catalog, view, previous, devices.DispositionApplied)
}

func readObservationFixture(t *testing.T, path string, target any) {
	t.Helper()
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, target), path)
}

func requireAcceptedObservation(
	t *testing.T, catalog *devices.TypeCatalog, view devices.EntityWithState,
	value devices.Value, want devices.ObservationDisposition,
) devices.Value {
	t.Helper()
	got, disposition, rejection, err := devices.ClassifyObservation(catalog, view, value, nil)
	require.NoError(t, err)
	require.Equal(t, want, disposition)
	require.Nil(t, rejection)
	require.JSONEq(t, string(value), string(got))
	return got
}
