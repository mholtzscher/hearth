package accuweather

import (
	"time"

	"github.com/mholtzscher/hearth/sdk/adapter"
	"github.com/mholtzscher/hearth/sdk/adapter/numericsensorv1"
	contractnumericsensorv1 "github.com/mholtzscher/hearth/sdk/entitytypes/numericsensorv1"
	"github.com/mholtzscher/hearth/sdk/entitytypes/quantitykind"
	"github.com/mholtzscher/hearth/sdk/entitytypes/quantityscale"
)

const (
	maxCount    = 1_000_000
	levelSuffix = "-level"
	countSuffix = "-count"
)

// item defines one AirAndPollen entry's registration, decoding and publication.
// Each item has a numeric level Entity whose scale names its levels; counted
// items also have a numeric count Entity.
type item struct {
	key, field, provider, name string
	levels                     []level
	counted                    bool
}

// level is one AccuWeather CategoryValue, from 1, with Hearth's words for it.
type level struct {
	words   string
	concern quantityscale.Concern
}

// pollenLevels follow AccuWeather's pollen and mold categories.
func pollenLevels() []level {
	return []level{
		{"Low", quantityscale.ConcernNormal},
		{"Moderate", quantityscale.ConcernElevated},
		{"High", quantityscale.ConcernElevated},
		{"Very high", quantityscale.ConcernHigh},
		{"Extreme", quantityscale.ConcernHigh},
	}
}

// airQualityLevels follow AccuWeather's air-quality categories, which use the
// EPA names.
func airQualityLevels() []level {
	return []level{
		{"Good", quantityscale.ConcernNormal},
		{"Moderate", quantityscale.ConcernElevated},
		{"Unhealthy for sensitive groups", quantityscale.ConcernElevated},
		{"Unhealthy", quantityscale.ConcernHigh},
		{"Very unhealthy", quantityscale.ConcernHigh},
		{"Hazardous", quantityscale.ConcernHigh},
	}
}

func items() []item {
	return []item{
		{"tree-pollen", "tree_pollen", "Tree", "Tree Pollen", pollenLevels(), true},
		{"grass-pollen", "grass_pollen", "Grass", "Grass Pollen", pollenLevels(), true},
		{"ragweed-pollen", "ragweed_pollen", "Ragweed", "Ragweed Pollen", pollenLevels(), true},
		{"mold", "mold", "Mold", "Mold", pollenLevels(), true},
		// The air-quality value is an index, not a count, and is not published.
		{"air-quality", "air_quality", "AirQuality", "Air Quality", airQualityLevels(), false},
	}
}

// maximumLevel is the item's highest AccuWeather CategoryValue.
func (i item) maximumLevel() int { return len(i.levels) }

// entityKeys lists the item's Entity keys in registration order.
func (i item) entityKeys() []string {
	keys := []string{i.key + levelSuffix}
	if i.counted {
		keys = append(keys, i.key+countSuffix)
	}
	return keys
}

func (i item) levelSupport() numericsensorv1.Support {
	kind := quantitykind.CategoryLevel
	scaleKind := string(quantityscale.KindCategory)
	bands := make(contractnumericsensorv1.StateSupportScaleBands, 0, len(i.levels))
	for index, l := range i.levels {
		bands = append(bands, contractnumericsensorv1.StateSupportScaleBandsItem{
			From: float64(index + 1), Words: l.words, Concern: string(l.concern),
		})
	}
	return numericsensorv1.Support{State: numericsensorv1.StateSupport{
		Minimum: 1, Maximum: float64(i.maximumLevel()), Unit: "1", QuantityKind: &kind,
		Scale: &contractnumericsensorv1.StateSupportScale{Kind: &scaleKind, Bands: &bands},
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
	descriptors := []adapter.EntityDescriptor{level}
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
	observations := map[string]adapter.Observation{i.key + levelSuffix: level}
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
