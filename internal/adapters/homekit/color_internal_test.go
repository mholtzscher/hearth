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
		red, green, blue := hsToRGB(tc.color)
		assert.Equal(t, [3]int64{tc.red, tc.green, tc.blue}, [3]int64{red, green, blue}, "%+v", tc.color)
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
			red, green, blue := hsToRGB(hueSaturation{float64(hue), float64(saturation)})
			back := rgbToHS(red, green, blue)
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
