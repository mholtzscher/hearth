package homekit

import (
	"math"

	"github.com/mholtzscher/hearth/adapters/homekit/third_party/hap/characteristic"
	"github.com/mholtzscher/hearth/adapters/homekit/third_party/hap/service"
)

func mapSensor(b *accessoryBuilder) error {
	primary := true
	for _, item := range b.exposure.Entities {
		var s *service.S
		var c *characteristic.C
		var read func(Entity) (any, bool)
		switch string(item.Role) {
		case "temperature":
			sensor := service.NewTemperatureSensor()
			sensor.CurrentTemperature.MinVal = minSensorTemperature
			s = sensor.S
			c = sensor.CurrentTemperature.C
			read = func(e Entity) (any, bool) {
				v, ok := stateValue[int64](e)
				return celsius(v), ok
			}
		case "humidity":
			sensor := service.NewHumiditySensor()
			s, c, read = sensor.S, sensor.CurrentRelativeHumidity.C, readNumber
		case string(roleIlluminance):
			sensor := service.NewLightSensor()
			s, c, read = sensor.S, sensor.CurrentAmbientLightLevel.C, readLightLevel
		case string(roleCarbonDioxide):
			sensor := service.NewCarbonDioxideSensor()
			level := characteristic.NewCarbonDioxideLevel()
			sensor.AddC(level.C)
			b.bind(level.C, item.EntityID, readCarbonDioxide, nil)
			s, c, read = sensor.S, sensor.CarbonDioxideDetected.C, carbonDioxideDetected
		case "contact":
			sensor := service.NewContactSensor()
			s, c = sensor.S, sensor.ContactSensorState.C
			read = binaryReader(item.Inverted, false)
		case "motion":
			sensor := service.NewMotionSensor()
			s, c = sensor.S, sensor.MotionDetected.C
			read = binaryReader(item.Inverted, true)
		case "occupancy":
			sensor := service.NewOccupancySensor()
			s, c = sensor.S, sensor.OccupancyDetected.C
			read = binaryReader(item.Inverted, false)
		case "leak":
			sensor := service.NewLeakSensor()
			s, c = sensor.S, sensor.LeakDetected.C
			read = binaryReader(item.Inverted, false)
		default:
			continue
		}
		b.bind(c, item.EntityID, read, nil)
		if err := b.addService(slot(item), s, primary); err != nil {
			return err
		}
		primary = false
	}
	return mapAirQuality(b, primary)
}

// readLightLevel clamps lux to the HomeKit range, which excludes darkness.
func readLightLevel(e Entity) (any, bool) {
	v, ok := stateValue[float64](e)
	if !ok || math.IsNaN(v) {
		return nil, false
	}
	return min(max(v, minLightLevel), maxLightLevel), true
}

func readCarbonDioxide(e Entity) (any, bool) {
	v, ok := stateValue[float64](e)
	if !ok || math.IsNaN(v) {
		return nil, false
	}
	return min(max(v, 0), maxCarbonDioxide), true
}

func carbonDioxideDetected(e Entity) (any, bool) {
	v, ok := stateValue[float64](e)
	if !ok || math.IsNaN(v) {
		return nil, false
	}
	if v >= carbonDioxideAbnormal {
		return characteristic.CarbonDioxideDetectedCO2LevelsAbnormal, true
	}
	return characteristic.CarbonDioxideDetectedCO2LevelsNormal, true
}

func binaryReader(inverted, boolean bool) func(Entity) (any, bool) {
	return func(e Entity) (any, bool) {
		value, ok := stateValue[bool](e)
		if !ok {
			return nil, false
		}
		if inverted {
			value = !value
		}
		if boolean {
			return value, true
		}
		if value {
			return 1, true
		}
		return 0, true
	}
}
