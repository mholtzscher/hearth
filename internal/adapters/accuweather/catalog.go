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
	levelSuffix            = "-level"
	categorySuffix         = "-category"
)

// entitySuffixes name each item's Entities in registration order.
func entitySuffixes() []string { return []string{levelSuffix, categorySuffix} }

// item defines one AirAndPollen entry's registration, decoding and publication.
// Each item has a numeric level Entity and a text category Entity.
type item struct {
	key, field, provider, name string
	maximumLevel               int
	quantityKind               string
}

func items() []item {
	return []item{
		{"tree-pollen", "tree_pollen", "Tree", "Tree Pollen", pollenMaximumLevel, quantitykind.AllergenLevel},
		{"grass-pollen", "grass_pollen", "Grass", "Grass Pollen", pollenMaximumLevel, quantitykind.AllergenLevel},
		{
			"ragweed-pollen",
			"ragweed_pollen",
			"Ragweed",
			"Ragweed Pollen",
			pollenMaximumLevel,
			quantitykind.AllergenLevel,
		},
		{"mold", "mold", "Mold", "Mold", pollenMaximumLevel, quantitykind.AllergenLevel},
		// Air-quality categories are not allergen levels, so the level stays unclassified.
		{"air-quality", "air_quality", "AirQuality", "Air Quality", airQualityMaximumLevel, ""},
	}
}

func (i item) levelSupport() numericsensorv1.Support {
	support := numericsensorv1.Support{
		State: numericsensorv1.StateSupport{Minimum: 1, Maximum: float64(i.maximumLevel), Unit: "1"},
	}
	if i.quantityKind != "" {
		support.State.QuantityKind = &i.quantityKind
	}
	return support
}

func (i item) descriptors() ([]adapter.EntityDescriptor, error) {
	level, err := numericsensorv1.NewEntityDescriptor(adapter.EntityMetadata{
		Key: i.key + levelSuffix, ExternalID: "location/" + i.key + levelSuffix, Name: i.name + " Level",
	}, i.levelSupport())
	if err != nil {
		return nil, err
	}
	category, err := textsensorv1.NewEntityDescriptor(adapter.EntityMetadata{
		Key: i.key + categorySuffix, ExternalID: "location/" + i.key + categorySuffix, Name: i.name,
	}, textsensorv1.Support{})
	if err != nil {
		return nil, err
	}
	return []adapter.EntityDescriptor{level, category}, nil
}

func (i item) observations(ids map[string]string, value Level, receivedAt time.Time) ([]adapter.Observation, error) {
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
	return []adapter.Observation{level, category}, nil
}
