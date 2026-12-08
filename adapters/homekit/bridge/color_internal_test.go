package homekit

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRGBConversionKnownColors(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		color            hueSaturation
		red, green, blue int64
	}{
		{hueSaturation{0, 100}, 255, 0, 0},
		{hueSaturation{60, 100}, 255, 255, 0},
		{hueSaturation{120, 100}, 0, 255, 0},
		{hueSaturation{240, 100}, 0, 0, 255},
		{hueSaturation{300, 100}, 255, 0, 255},
		{hueSaturation{30, 50}, 255, 191, 128},
		{hueSaturation{200, 0}, 255, 255, 255},
	} {
		r, g, b := hsToRGB(tc.color)
		assert.Equal(t, [3]int64{tc.red, tc.green, tc.blue},
			[3]int64{scaled(r, maxRGB), scaled(g, maxRGB), scaled(b, maxRGB)}, "%+v", tc.color)
	}
	assert.Equal(t, hueSaturation{}, rgbToHS(0, 0, 0), "black has no hue or saturation")
	assert.Equal(t, hueSaturation{hue: 0, saturation: 0}, rgbToHS(40, 40, 40))
	assert.Equal(t, hueSaturation{hue: 240, saturation: 100}, rgbToHS(0, 0, 128), "value does not change hue")
}

// HomeKit reads back the hue and saturation it wrote, within the 8-bit
// precision of RGB: hue resolution falls as the color nears white.
func TestRGBConversionRoundTripsHomeKitColors(t *testing.T) {
	t.Parallel()
	for saturation := 0; saturation <= maxPercent; saturation++ {
		for hue := range maxHue {
			r, g, b := hsToRGB(hueSaturation{float64(hue), float64(saturation)})
			back := rgbToHS(float64(scaled(r, maxRGB)), float64(scaled(g, maxRGB)), float64(scaled(b, maxRGB)))
			gotHue, gotSaturation := math.Mod(math.Round(back.hue), maxHue), math.Round(back.saturation)
			hueError := math.Abs(gotHue - float64(hue))
			hueError = min(hueError, maxHue-hueError)
			tolerance := 0.0
			if saturation < 50 {
				tolerance = 1
			}
			if gotSaturation != float64(saturation) || (saturation >= 20 && hueError > tolerance) {
				t.Fatalf("hue %d saturation %d became hue %v saturation %v", hue, saturation, gotHue, gotSaturation)
			}
		}
	}
}

func TestXYConversionKnownColors(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name             string
		x, y             float64
		hue, hueAccuracy float64
		saturation       float64
	}{
		{"sRGB red primary", 0.64, 0.33, 0, 0, 100},
		{"sRGB green primary", 0.30, 0.60, 120, 0, 100},
		{"sRGB blue primary", 0.15, 0.06, 240, 0, 100},
		{"D65 white", 0.3127, 0.3290, 0, 0, 0},
		{"beyond the sRGB green edge clips to a saturated green", 0.17, 0.70, 120, 5, 100},
	} {
		color := xyToHS(tc.x, tc.y)
		if tc.saturation != 0 {
			assert.InDelta(t, tc.hue, math.Mod(math.Round(color.hue), maxHue), tc.hueAccuracy, tc.name)
		}
		assert.InDelta(t, tc.saturation, math.Round(color.saturation), 0, tc.name)
	}
	x, y := rgbToXY(1, 0, 0)
	assert.InDelta(t, 0.64, x, 0.0001)
	assert.InDelta(t, 0.33, y, 0.0001)
	x, y = rgbToXY(1, 1, 1)
	assert.InDelta(t, 0.3127, x, 0.0001)
	assert.InDelta(t, 0.3290, y, 0.0001)
}

// HomeKit reads back the hue and saturation it wrote, within the 10⁻⁴
// precision of colorxy/v1.
func TestXYConversionRoundTripsHomeKitColors(t *testing.T) {
	t.Parallel()
	for saturation := 0; saturation <= maxPercent; saturation++ {
		for hue := range maxHue {
			x, y := rgbToXY(hsToRGB(hueSaturation{float64(hue), float64(saturation)}))
			back := xyToHS(float64(scaled(x, chromaticityScale))/chromaticityScale,
				float64(scaled(y, chromaticityScale))/chromaticityScale)
			gotHue, gotSaturation := math.Mod(math.Round(back.hue), maxHue), math.Round(back.saturation)
			hueError := math.Abs(gotHue - float64(hue))
			hueError = min(hueError, maxHue-hueError)
			tolerance := 0.0
			if saturation < 10 {
				tolerance = 3
			}
			if math.Abs(gotSaturation-float64(saturation)) > 1 || (saturation > 0 && hueError > tolerance) {
				t.Fatalf("hue %d saturation %d became hue %v saturation %v", hue, saturation, gotHue, gotSaturation)
			}
		}
	}
}

func TestXYColorWriteAndRead(t *testing.T) {
	t.Parallel()
	light := Entity{Type: "hearth.colorxy/v1",
		State: &EntityState{Value: json.RawMessage(`{"active":true,"x":6400,"y":3300}`)}}
	hue, ok := readHue(light)
	assert.True(t, ok)
	assert.InDelta(t, 0.0, hue, 0)
	got, ok := colorParameters(map[string]any{"hue": int64(240)}, light)
	assert.True(t, ok)
	assert.Equal(t, map[string]any{"x": int64(1500), "y": int64(600)}, got, "saturation 100 comes from State")
	light.State.Value = json.RawMessage(`{"active":true,"x":0,"y":0}`)
	_, ok = readHue(light)
	assert.False(t, ok, "y of 0 has no color")

	// In color-temperature mode the XY State still holds the white point, and a
	// single-half write takes its missing half from it regardless of active.
	light.State.Value = json.RawMessage(`{"active":false,"x":3127,"y":3290}`)
	got, ok = colorParameters(map[string]any{"hue": int64(240)}, light)
	assert.True(t, ok)
	assert.Equal(t, map[string]any{"x": int64(3127), "y": int64(3290)}, got)
}

func TestRGBColorWriteFillsMissingHalfFromState(t *testing.T) {
	t.Parallel()
	light := Entity{Type: "hearth.colorrgb/v1",
		State: &EntityState{Value: json.RawMessage(`{"active":true,"red":255,"green":0,"blue":0}`)}}
	got, ok := colorParameters(map[string]any{"hue": int64(240)}, light)
	assert.True(t, ok)
	assert.Equal(t, map[string]any{"red": int64(0), "green": int64(0), "blue": int64(255)}, got)
	got, ok = colorParameters(map[string]any{"saturation": int64(0)}, light)
	assert.True(t, ok)
	assert.Equal(t, map[string]any{"red": int64(255), "green": int64(255), "blue": int64(255)}, got)

	light.State = nil
	_, ok = colorParameters(map[string]any{"hue": int64(240)}, light)
	assert.False(t, ok, "a missing half needs State")
	got, ok = colorParameters(map[string]any{"hue": int64(120), "saturation": int64(100)}, light)
	assert.True(t, ok, "a complete write does not need State")
	assert.Equal(t, map[string]any{"red": int64(0), "green": int64(255), "blue": int64(0)}, got)
}

func TestRGBColorReadsAsRoundedHueAndSaturation(t *testing.T) {
	t.Parallel()
	light := Entity{Type: "hearth.colorrgb/v1",
		State: &EntityState{Value: json.RawMessage(`{"active":true,"red":255,"green":191,"blue":128}`)}}
	hue, ok := readHue(light)
	assert.True(t, ok)
	assert.InDelta(t, 30.0, hue, 0)
	saturation, ok := readSaturation(light)
	assert.True(t, ok)
	assert.InDelta(t, 50.0, saturation, 0)
	_, ok = readHue(Entity{Type: "hearth.colorrgb/v1"})
	assert.False(t, ok)
	light.State.Value = json.RawMessage(`{"active":true,"red":255,"green":0,"blue":1}`)
	hue, ok = readHue(light)
	assert.True(t, ok)
	assert.InDelta(t, 0.0, hue, 0, "359.8° rounds to 360, which HomeKit reads as 0")
}
