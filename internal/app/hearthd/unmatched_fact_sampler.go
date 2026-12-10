package hearthd

import (
	"math"
	"math/rand/v2"
	"sync/atomic"

	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"

	automationsnats "github.com/mholtzscher/hearth/internal/modules/automations/nats"
	"github.com/mholtzscher/hearth/internal/process/telemetry"
)

// UnmatchedFactSampler keeps every Device Fact consume trace that matched an
// Automation or failed, and a configured share of those that matched none. Unmatched
// Facts are most of Core's traces and explain nothing, while Runs are linked
// roots of their own, so dropping an unmatched consume trace never hides a
// Run.
type UnmatchedFactSampler struct {
	ratioBits atomic.Uint64
}

// NewUnmatchedFactSampler starts at the default ratio; SetRatio applies the
// configured one once configuration loads.
func NewUnmatchedFactSampler() *UnmatchedFactSampler {
	sampler := &UnmatchedFactSampler{}
	sampler.SetRatio(DefaultUnmatchedFactSampleRatio)
	return sampler
}

// SetRatio sets the share, from 0 to 1, of unmatched consume traces to keep.
func (sampler *UnmatchedFactSampler) SetRatio(ratio float64) {
	sampler.ratioBits.Store(math.Float64bits(ratio))
}

// Filter returns the telemetry filter that applies the sampler.
func (sampler *UnmatchedFactSampler) Filter() telemetry.RootSpanFilter {
	return telemetry.RootSpanFilter{Names: []string{automationsnats.DeviceFactConsumeSpan}, Keep: sampler.keep}
}

func (sampler *UnmatchedFactSampler) keep(root sdktrace.ReadOnlySpan) bool {
	if root.Status().Code == codes.Error {
		return true
	}
	for _, attr := range root.Attributes() {
		switch {
		case string(attr.Key) == automationsnats.MatchedAutomationsAttribute && attr.Value.AsInt64() > 0,
			attr.Key == "error.type":
			return true
		}
	}
	roll := rand.Float64() //nolint:gosec // Sampling needs no secure randomness.
	return roll < math.Float64frombits(sampler.ratioBits.Load())
}
