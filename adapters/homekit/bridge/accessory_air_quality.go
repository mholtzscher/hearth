package homekit

import (
	"math"

	"github.com/mholtzscher/hearth/adapters/homekit/third_party/hap/characteristic"
	"github.com/mholtzscher/hearth/adapters/homekit/third_party/hap/service"
)

// mapAirQuality combines a sensor's AQI and particulate roles into one
// AirQualitySensor. AirQuality follows the AQI when it is assigned, otherwise
// PM2.5; PM10 alone leaves it unknown.
func mapAirQuality(b *accessoryBuilder, primary bool) error {
	var items []RoleAssignment
	var quality func(Entity) (any, bool)
	for _, source := range []struct {
		role    Role
		quality func(Entity) (any, bool)
	}{
		{roleAQI, airQualityReader(aqiAirQuality)},
		{rolePM25, airQualityReader(airQuality)},
		{rolePM10, func(Entity) (any, bool) { return characteristic.AirQualityUnknown, true }},
	} {
		if item, exists := assignment(b.exposure, source.role); exists {
			items = append(items, item)
			if quality == nil {
				quality = source.quality
			}
		}
	}
	if len(items) == 0 {
		return nil
	}
	s := service.NewAirQualitySensor()
	b.bind(s.AirQuality.C, items[0].EntityID, quality, nil)
	if pm, exists := assignment(b.exposure, rolePM25); exists {
		addPM25Density(b, s.S, pm.EntityID)
	}
	if pm, exists := assignment(b.exposure, rolePM10); exists {
		density := characteristic.NewPM10Density()
		density.Unit = characteristic.UnitMicrogramsPerCubicMeter
		s.AddC(density.C)
		b.bind(density.C, pm.EntityID, readNumber, nil)
	}
	// Use the earliest slot among the current assignments.
	first := items[0]
	for _, item := range items[1:] {
		if b.exposure.Slots[slot(item)] < b.exposure.Slots[slot(first)] {
			first = item
		}
	}
	return b.addService(slot(first), s.S, primary)
}

func addPM25Density(b *accessoryBuilder, s *service.S, entityID string) {
	density := characteristic.NewPM2_5Density()
	density.Unit = characteristic.UnitMicrogramsPerCubicMeter
	s.AddC(density.C)
	b.bind(density.C, entityID, readNumber, nil)
}

// airQualityReader reads a numeric Entity as a HomeKit AirQuality category.
func airQualityReader(category func(float64) int) func(Entity) (any, bool) {
	return func(e Entity) (any, bool) {
		v, ok := stateValue[float64](e)
		if !ok || math.IsNaN(v) {
			return nil, false
		}
		return category(v), true
	}
}
