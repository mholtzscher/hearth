package quantityscale_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/mholtzscher/hearth/sdk/entitytypes/quantityscale"
)

func TestResolveExpandsStandardsAndChecksWrittenOutBands(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, scale, unit, want string
	}{
		{"standard", `{"standard":"epa_pm25_2024"}`, "µg/m³", ""},
		{"category", `{"kind":"category","bands":[{"from":1,"words":"Low","concern":"normal"},{"from":2,"words":"High","concern":"high"}]}`, "1", ""},
		{"continuous", `{"kind":"continuous","bands":[{"from":0,"words":"Dry","concern":"neutral"},{"from":20.5,"words":"Moist","concern":"neutral"}]}`, "%", ""},
		{"unknown standard", `{"standard":"nz_aqi"}`, "index", "unknown standard"},
		{"standard unit", `{"standard":"us_aqi"}`, "µg/m³", "needs unit"},
		{"standard with bands", `{"standard":"who_uv","bands":[{"from":0,"words":"Low","concern":"normal"}]}`, "index", "cannot also"},
		{"unknown kind", `{"kind":"stepped","bands":[{"from":1,"words":"Low","concern":"normal"},{"from":2,"words":"High","concern":"high"}]}`, "1", "unknown scale kind"},
		{"one band", `{"kind":"category","bands":[{"from":1,"words":"Low","concern":"normal"}]}`, "1", "two bands"},
		{"fractional level", `{"kind":"category","bands":[{"from":1,"words":"Low","concern":"normal"},{"from":1.5,"words":"High","concern":"high"}]}`, "1", "whole level"},
		{"repeated start", `{"kind":"continuous","bands":[{"from":1,"words":"Low","concern":"normal"},{"from":1,"words":"High","concern":"high"}]}`, "1", "above the band before"},
		{"blank words", `{"kind":"continuous","bands":[{"from":1,"words":"Low","concern":"normal"},{"from":2,"words":"  ","concern":"high"}]}`, "1", "needs words"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := quantityscale.Resolve(json.RawMessage(tc.scale), tc.unit)
			if tc.want == "" && err != nil {
				t.Fatalf("Resolve = %v", err)
			}
			if tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("Resolve = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestResolveNamesTheStandardAndCopiesItsBands(t *testing.T) {
	t.Parallel()
	first, err := quantityscale.Resolve(json.RawMessage(`{"standard":"who_uv"}`), "index")
	if err != nil {
		t.Fatal(err)
	}
	want := []quantityscale.Band{
		{From: 0, Words: "Low", Concern: quantityscale.ConcernNormal},
		{From: 3, Words: "Moderate", Concern: quantityscale.ConcernElevated},
		{From: 6, Words: "High", Concern: quantityscale.ConcernElevated},
		{From: 8, Words: "Very high", Concern: quantityscale.ConcernHigh},
		{From: 11, Words: "Extreme", Concern: quantityscale.ConcernHigh},
	}
	if first.Standard != quantityscale.StandardWHOUVIndex || first.Kind != quantityscale.KindContinuous ||
		!reflect.DeepEqual(first.Bands, want) {
		t.Fatalf("scale = %+v", first)
	}
	first.Bands[0].From = 99
	second, err := quantityscale.Resolve(json.RawMessage(`{"standard":"who_uv"}`), "index")
	if err != nil || second.Bands[0].From != 0 {
		t.Fatalf("a caller's change leaked into the standard: %+v %v", second, err)
	}
}

func TestResolveReportsUnknownStandardsByIdentity(t *testing.T) {
	t.Parallel()
	_, err := quantityscale.Resolve(json.RawMessage(`{"standard":"nz_aqi"}`), "index")
	if !errors.Is(err, quantityscale.ErrUnknownStandard) {
		t.Fatalf("err = %v", err)
	}
}

func TestValidateChecksWrittenOutBandsAgainstTheRange(t *testing.T) {
	t.Parallel()
	category := json.RawMessage(
		`{"kind":"category","bands":[{"from":1,"words":"Low","concern":"normal"},{"from":5,"words":"Extreme","concern":"high"}]}`,
	)
	if err := quantityscale.Validate(category, "1", 1, 5); err != nil {
		t.Fatalf("bands at the range ends: %v", err)
	}
	if err := quantityscale.Validate(category, "1", 1, 4); err == nil {
		t.Fatal("a band above the maximum was accepted")
	}
	if err := quantityscale.Validate(category, "1", 2, 5); err == nil {
		t.Fatal("a band below the minimum was accepted")
	}
	// A standard is Hearth's own; only its unit must match.
	standard := json.RawMessage(`{"standard":"us_aqi"}`)
	if err := quantityscale.Validate(standard, "index", 0, 100); err != nil {
		t.Fatalf("standard against a narrower range: %v", err)
	}
}

// The standards carry the published breakpoints, so a reading lands in the
// band the agencies name for it.
func TestStandardsStartEachBandAtItsPublishedBreakpoint(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		standard, unit string
		starts         []float64
	}{
		{quantityscale.StandardUSAQI, "index", []float64{0, 51, 101, 151, 201, 301}},
		{quantityscale.StandardEPAPM25, "µg/m³", []float64{0, 9.1, 35.5, 55.5, 125.5, 225.5}},
		{quantityscale.StandardWHOUVIndex, "index", []float64{0, 3, 6, 8, 11}},
	} {
		scale, err := quantityscale.Resolve(json.RawMessage(`{"standard":"`+tc.standard+`"}`), tc.unit)
		if err != nil {
			t.Fatalf("%s: %v", tc.standard, err)
		}
		starts := make([]float64, 0, len(scale.Bands))
		for _, band := range scale.Bands {
			starts = append(starts, band.From)
		}
		if !reflect.DeepEqual(starts, tc.starts) {
			t.Errorf("%s starts = %v, want %v", tc.standard, starts, tc.starts)
		}
	}
}
