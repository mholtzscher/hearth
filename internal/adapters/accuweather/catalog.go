package accuweather

import (
	"time"

	"github.com/mholtzscher/hearth/entitytypes/quantitykind"
	"github.com/mholtzscher/hearth/sdk/adapter"
	"github.com/mholtzscher/hearth/sdk/adapter/numericsensorv1"
	"github.com/mholtzscher/hearth/sdk/adapter/textsensorv1"
)

const (
	pollenMaximumLevel     = 5
	airQualityMaximumLevel = 6
	maxCount               = 1_000_000
	levelSuffix            = "-level"
	categorySuffix         = "-category"
	countSuffix            = "-count"
)

// item defines one AirAndPollen entry's registration, decoding and publication.
// Each item has a numeric level Entity and a text category Entity; counted
// items also have a numeric count Entity.
type item struct {
	key, field, provider, name string
	maximumLevel               int
	counted                    bool
}

func items() []item {
	return []item{
		{"tree-pollen", "tree_pollen", "Tree", "Tree Pollen", pollenMaximumLevel, true},
		{"grass-pollen", "grass_pollen", "Grass", "Grass Pollen", pollenMaximumLevel, true},
		{"ragweed-pollen", "ragweed_pollen", "Ragweed", "Ragweed Pollen", pollenMaximumLevel, true},
		{"mold", "mold", "Mold", "Mold", pollenMaximumLevel, true},
		// The air-quality value is an index, not a count, and is not published.
		{"air-quality", "air_quality", "AirQuality", "Air Quality", airQualityMaximumLevel, false},
	}
}

// entityKeys lists the item's Entity keys in registration order.
func (i item) entityKeys() []string {
	keys := []string{i.key + levelSuffix, i.key + categorySuffix}
	if i.counted {
		keys = append(keys, i.key+countSuffix)
	}
	return keys
}

func (i item) levelSupport() numericsensorv1.Support {
	kind := quantitykind.CategoryLevel
	return numericsensorv1.Support{State: numericsensorv1.StateSupport{
		Minimum: 1, Maximum: float64(i.maximumLevel), Unit: "1", QuantityKind: &kind,
	}}
}

func countSupport() numericsensorv1.Support {
	kind := quantitykind.AllergenConcentration
	return numericsensorv1.Support{State: numericsensorv1.StateSupport{
		Minimum: 0, Maximum: maxCount, Unit: "/m³", QuantityKind: &kind,
	}}
}

func (i item) descriptors() ([]adapter.EntityDescriptor, error) {
	metadata := func(suffix, name string) adapter.EntityMetadata {
		return adapter.EntityMetadata{Key: i.key + suffix, ExternalID: "location/" + i.key + suffix, Name: name}
	}
	level, err := numericsensorv1.NewEntityDescriptor(metadata(levelSuffix, i.name+" Level"), i.levelSupport())
	if err != nil {
		return nil, err
	}
	category, err := textsensorv1.NewEntityDescriptor(metadata(categorySuffix, i.name), textsensorv1.Support{})
	if err != nil {
		return nil, err
	}
	descriptors := []adapter.EntityDescriptor{level, category}
	if i.counted {
		count, countErr := numericsensorv1.NewEntityDescriptor(metadata(countSuffix, i.name+" Count"), countSupport())
		if countErr != nil {
			return nil, countErr
		}
		descriptors = append(descriptors, count)
	}
	return descriptors, nil
}

// observations returns one Observation per published Entity, keyed by Entity key.
func (i item) observations(
	ids map[string]string,
	value Level,
	receivedAt time.Time,
) (map[string]adapter.Observation, error) {
	level, err := numericsensorv1.NewObservation(numericsensorv1.ObservationInput{
		EntityID: ids[i.key+levelSuffix], Support: i.levelSupport(), State: numericsensorv1.State(value.Level),
		AdapterReceivedAt: receivedAt,
	})
	if err != nil {
		return nil, err
	}
	category, err := textsensorv1.NewObservation(textsensorv1.ObservationInput{
		EntityID: ids[i.key+categorySuffix], Support: textsensorv1.Support{},
		State: textsensorv1.State(value.Category), AdapterReceivedAt: receivedAt,
	})
	if err != nil {
		return nil, err
	}
	observations := map[string]adapter.Observation{i.key + levelSuffix: level, i.key + categorySuffix: category}
	if i.counted && value.Count != nil {
		count, countErr := numericsensorv1.NewObservation(numericsensorv1.ObservationInput{
			EntityID: ids[i.key+countSuffix], Support: countSupport(),
			State: numericsensorv1.State(*value.Count), AdapterReceivedAt: receivedAt,
		})
		if countErr != nil {
			return nil, countErr
		}
		observations[i.key+countSuffix] = count
	}
	return observations, nil
}
