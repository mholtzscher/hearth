package homekit

import (
	"math"

	"github.com/mholtzscher/hearth/entitytypes/colorhsv1"
	"github.com/mholtzscher/hearth/entitytypes/colorrgbv1"
)

// HSV places hues on a hexagon of six 60° sectors.
const (
	maxRGB           = 255
	degreesPerSector = 60
	hueSectors       = 6
	// In hsToRGB, a channel is at full value from this sector of its shifted
	// hue until the hexagon wraps.
	fullValueSector = 4
	// The offsets center each channel's full-value span on its own hue: red
	// at 0°, green at 120° and blue at 240°.
	redOffset, greenOffset, blueOffset = 5, 3, 1
	// rgbToHS centers green hues on sector 2 and blue hues on sector 4.
	greenSector, blueSector = 2, 4
)

// hueSaturation is a HomeKit color: hue in degrees and saturation in percent.
// Brightness stays with the light's brightness role.
type hueSaturation struct{ hue, saturation float64 }

// currentColor reads a color Entity's State as HomeKit hue and saturation.
func currentColor(entity Entity) (hueSaturation, bool) {
	if entity.Type == colorrgbv1.TypeID {
		state, ok := stateValue[colorrgbv1.State](entity)
		return rgbToHS(state.Red, state.Green, state.Blue), ok
	}
	state, ok := stateValue[colorhsv1.State](entity)
	return hueSaturation{hue: float64(state.Hue), saturation: float64(state.Saturation)}, ok
}

func readHue(e Entity) (any, bool) {
	color, ok := currentColor(e)
	return math.Mod(math.Round(color.hue), maxHue), ok
}

func readSaturation(e Entity) (any, bool) {
	color, ok := currentColor(e)
	return math.Round(color.saturation), ok
}

// colorParameters converts a coalesced hue and saturation write into the set
// parameters of the Entity's color type. A missing half comes from State.
func colorParameters(parameters map[string]any, entity Entity) (map[string]any, bool) {
	color, known := currentColor(entity)
	hue, hasHue := parameters["hue"].(int64)
	saturation, hasSaturation := parameters["saturation"].(int64)
	if !known && (!hasHue || !hasSaturation) {
		return nil, false
	}
	if hasHue {
		color.hue = float64(hue)
	}
	if hasSaturation {
		color.saturation = float64(saturation)
	}
	red, green, blue := hsToRGB(color)
	return map[string]any{"red": red, "green": green, "blue": blue}, true
}

func rgbToHS(red, green, blue int64) hueSaturation {
	r, g, b := float64(red), float64(green), float64(blue)
	high, low := max(r, g, b), min(r, g, b)
	if high == 0 {
		return hueSaturation{}
	}
	delta := high - low
	var sector float64
	switch {
	case delta == 0:
	case high == r:
		sector = (g - b) / delta
	case high == g:
		sector = (b-r)/delta + greenSector
	default:
		sector = (r-g)/delta + blueSector
	}
	hue := math.Mod(sector*degreesPerSector+maxHue, maxHue)
	return hueSaturation{hue: hue, saturation: maxPercent * delta / high}
}

// hsToRGB returns the red, green and blue channels of the color at full value.
func hsToRGB(color hueSaturation) (int64, int64, int64) {
	channel := func(offset float64) int64 {
		sector := math.Mod(offset+color.hue/degreesPerSector, hueSectors)
		dip := max(0, min(sector, fullValueSector-sector, 1))
		return int64(math.Round((1 - color.saturation/maxPercent*dip) * maxRGB))
	}
	return channel(redOffset), channel(greenOffset), channel(blueOffset)
}
