package homekit

import (
	"math"

	"github.com/mholtzscher/hearth/sdk/entitytypes/colorhsv1"
	"github.com/mholtzscher/hearth/sdk/entitytypes/colorrgbv1"
	"github.com/mholtzscher/hearth/sdk/entitytypes/colorxyv1"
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
	// colorxy/v1 coordinates are in units of 10⁻⁴.
	chromaticityScale = 10000
)

// The sRGB transfer function and D65 matrices from IEC 61966-2-1.
const (
	srgbLinearLimit  = 0.0031308
	srgbEncodedLimit = 0.04045
	srgbLinearSlope  = 12.92
	srgbGamma        = 2.4
	srgbOffset       = 0.055
)

func xyzToLinearRGB() [3][3]float64 {
	return [3][3]float64{
		{3.2404542, -1.5371385, -0.4985314},
		{-0.9692660, 1.8760108, 0.0415560},
		{0.0556434, -0.2040259, 1.0572252},
	}
}

func linearRGBToXYZ() [3][3]float64 {
	return [3][3]float64{
		{0.4124564, 0.3575761, 0.1804375},
		{0.2126729, 0.7151522, 0.0721750},
		{0.0193339, 0.1191920, 0.9503041},
	}
}

// hueSaturation is a HomeKit color: hue in degrees and saturation in percent.
// Brightness stays with the light's brightness role.
type hueSaturation struct{ hue, saturation float64 }

// currentColor reads a color Entity's State as HomeKit hue and saturation.
func currentColor(entity Entity) (hueSaturation, bool) {
	switch entity.Type {
	case colorrgbv1.TypeID:
		state, ok := stateValue[colorrgbv1.State](entity)
		return rgbToHS(float64(state.Red), float64(state.Green), float64(state.Blue)), ok
	case colorxyv1.TypeID:
		state, ok := stateValue[colorxyv1.State](entity)
		if !ok || state.Y == 0 {
			return hueSaturation{}, false
		}
		return xyToHS(float64(state.X)/chromaticityScale, float64(state.Y)/chromaticityScale), true
	default:
		state, ok := stateValue[colorhsv1.State](entity)
		return hueSaturation{hue: float64(state.Hue), saturation: float64(state.Saturation)}, ok
	}
}

func readHue(e Entity) (any, bool) {
	color, ok := currentColor(e)
	return math.Mod(math.Round(color.hue), maxHue), ok
}

func readSaturation(e Entity) (any, bool) {
	color, ok := currentColor(e)
	return math.Round(color.saturation), ok
}

// convertsColor reports whether HomeKit hue and saturation writes need
// conversion to the set parameters of the Entity's color type.
func convertsColor(entity Entity) bool {
	return entity.Type == colorrgbv1.TypeID || entity.Type == colorxyv1.TypeID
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
	r, g, b := hsToRGB(color)
	if entity.Type == colorxyv1.TypeID {
		x, y := rgbToXY(r, g, b)
		return map[string]any{"x": scaled(x, chromaticityScale), "y": scaled(y, chromaticityScale)}, true
	}
	return map[string]any{"red": scaled(r, maxRGB), "green": scaled(g, maxRGB), "blue": scaled(b, maxRGB)}, true
}

func scaled(value, scale float64) int64 { return int64(math.Round(value * scale)) }

// rgbToHS accepts channels on any common scale.
func rgbToHS(r, g, b float64) hueSaturation {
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

// hsToRGB returns the red, green and blue channels, from 0 to 1, of the color
// at full value.
func hsToRGB(color hueSaturation) (float64, float64, float64) {
	channel := func(offset float64) float64 {
		sector := math.Mod(offset+color.hue/degreesPerSector, hueSectors)
		dip := max(0, min(sector, fullValueSector-sector, 1))
		return 1 - color.saturation/maxPercent*dip
	}
	return channel(redOffset), channel(greenOffset), channel(blueOffset)
}

// xyToHS converts CIE 1931 chromaticity to the hue and saturation of the
// brightest sRGB color with that chromaticity. Colors outside the sRGB gamut
// clip to its edge.
func xyToHS(x, y float64) hueSaturation {
	rgb := transform(xyzToLinearRGB(), [3]float64{x / y, 1, (1 - x - y) / y})
	r, g, b := max(rgb[0], 0), max(rgb[1], 0), max(rgb[2], 0)
	high := max(r, g, b)
	if high == 0 {
		return hueSaturation{}
	}
	return rgbToHS(srgbEncode(r/high), srgbEncode(g/high), srgbEncode(b/high))
}

// rgbToXY converts sRGB channels from 0 to 1 to CIE 1931 chromaticity.
func rgbToXY(r, g, b float64) (float64, float64) {
	xyz := transform(linearRGBToXYZ(), [3]float64{srgbDecode(r), srgbDecode(g), srgbDecode(b)})
	sum := xyz[0] + xyz[1] + xyz[2]
	return xyz[0] / sum, xyz[1] / sum
}

func transform(m [3][3]float64, v [3]float64) [3]float64 {
	var result [3]float64
	for i, row := range m {
		for j, coefficient := range row {
			result[i] += coefficient * v[j]
		}
	}
	return result
}

func srgbEncode(linear float64) float64 {
	if linear <= srgbLinearLimit {
		return srgbLinearSlope * linear
	}
	return (1+srgbOffset)*math.Pow(linear, 1/srgbGamma) - srgbOffset
}

func srgbDecode(encoded float64) float64 {
	if encoded <= srgbEncodedLimit {
		return encoded / srgbLinearSlope
	}
	return math.Pow((encoded+srgbOffset)/(1+srgbOffset), srgbGamma)
}
