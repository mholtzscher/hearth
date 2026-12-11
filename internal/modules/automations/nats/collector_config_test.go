package nats //nolint:testpackage // Asserts the Collector config against this package's span and attribute constants.

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
)

// collectorConfig is the part of ClickStack's Collector config that decides
// Hearth's trace retention.
type collectorConfig struct {
	Processors struct {
		TailSampling tailSampling `yaml:"tail_sampling/hearth"`
	} `yaml:"processors"`
	Service struct {
		Pipelines map[string]struct {
			Processors []string `yaml:"processors"`
		} `yaml:"pipelines"`
	} `yaml:"service"`
}

type tailSampling struct {
	DecisionWait string           `yaml:"decision_wait"`
	NumTraces    int              `yaml:"num_traces"`
	Policies     []samplingPolicy `yaml:"policies"`
}

// samplingPolicy decodes a tail-sampling policy of any type. An and policy's
// sub-policies decode into the same shape.
type samplingPolicy struct {
	Name          string              `yaml:"name"`
	Type          string              `yaml:"type"`
	StatusCodes   statusCodePolicy    `yaml:"status_code"`
	OTTLCondition ottlConditionPolicy `yaml:"ottl_condition"`
	Probabilistic probabilisticPolicy `yaml:"probabilistic"`
	And           andPolicy           `yaml:"and"`
	Not           notPolicy           `yaml:"not"`
}

type statusCodePolicy struct {
	StatusCodes []string `yaml:"status_codes"`
}

type ottlConditionPolicy struct {
	Span []string `yaml:"span"`
}

type probabilisticPolicy struct {
	SamplingPercentage float64 `yaml:"sampling_percentage"`
}

type andPolicy struct {
	SubPolicies []samplingPolicy `yaml:"and_sub_policy"`
}

type notPolicy struct {
	SubPolicy *samplingPolicy `yaml:"not_sub_policy"`
}

// loadCollectorConfig reads the tracked Collector config from this package.
func loadCollectorConfig(t *testing.T) collectorConfig {
	t.Helper()
	path := filepath.Join("..", "..", "..", "..", "deployments", "clickstack", "otel", "custom.config.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read Collector config: %v", err)
	}
	var config collectorConfig
	if err = yaml.Unmarshal(raw, &config); err != nil {
		t.Fatalf("parse Collector config: %v", err)
	}
	return config
}

func policyNamed(t *testing.T, policies []samplingPolicy, name string) samplingPolicy {
	t.Helper()
	for _, policy := range policies {
		if policy.Name == name {
			return policy
		}
	}
	t.Fatalf("policy %q not found in %v", name, policyNames(policies))
	return samplingPolicy{}
}

func policyNames(policies []samplingPolicy) []string {
	names := make([]string, len(policies))
	for i, policy := range policies {
		names[i] = policy.Name
	}
	return names
}

func assertSpanCondition(t *testing.T, policy samplingPolicy, want string) {
	t.Helper()
	if got := policy.OTTLCondition.Span; !slices.Equal(got, []string{want}) {
		t.Errorf("policy %q span conditions = %q, want [%q]", policy.Name, got, want)
	}
}

func TestCollectorConfigKeepsTracesHearthNeedsToExplainActions(t *testing.T) {
	t.Parallel()
	config := loadCollectorConfig(t)

	pipeline, ok := config.Service.Pipelines["traces"]
	if !ok {
		t.Fatal("Collector config declares no traces pipeline")
	}
	// A custom config replaces the base processors list, so it must repeat it,
	// and tail sampling must decide before batch groups spans.
	wantPipeline := []string{"memory_limiter", "transform/session_id", "tail_sampling/hearth", "batch"}
	if !slices.Equal(pipeline.Processors, wantPipeline) {
		t.Fatalf("traces processors = %v, want %v", pipeline.Processors, wantPipeline)
	}

	sampling := config.Processors.TailSampling
	if sampling.DecisionWait != "15s" {
		t.Errorf("decision_wait = %q, want %q", sampling.DecisionWait, "15s")
	}
	if sampling.NumTraces <= 0 {
		t.Errorf("num_traces = %d, want a positive bound", sampling.NumTraces)
	}

	wantNames := []string{"error-spans", "consume-kept", "consume-remaining-ten-percent", "everything-else"}
	if names := policyNames(sampling.Policies); !slices.Equal(names, wantNames) {
		t.Fatalf("policies = %v, want %v", names, wantNames)
	}

	// The conditions select this package's consume span and the attributes
	// natswire and this package record on it.
	rootCondition := `IsRootSpan() and span.name == "` + DeviceFactConsumeSpan + `"`
	consumeKeptCondition := rootCondition +
		` and (span.attributes["` + MatchedAutomationsAttribute + `"] > 0 or span.attributes["` +
		RunsStartedAttribute + `"] > 0 or span.attributes["` + natswire.SettlementAttribute +
		`"] != "` + natswire.SettlementAck + `" or span.attributes["` +
		natswire.DeliveryAttemptAttribute + `"] > 1)`

	errorSpans := policyNamed(t, sampling.Policies, "error-spans")
	if errorSpans.Type != "status_code" {
		t.Errorf("error-spans type = %q, want %q", errorSpans.Type, "status_code")
	}
	if !slices.Contains(errorSpans.StatusCodes.StatusCodes, "ERROR") {
		t.Errorf("error-spans status codes = %v, want ERROR", errorSpans.StatusCodes.StatusCodes)
	}

	consumeKept := policyNamed(t, sampling.Policies, "consume-kept")
	if consumeKept.Type != "ottl_condition" {
		t.Errorf("consume-kept type = %q, want %q", consumeKept.Type, "ottl_condition")
	}
	assertSpanCondition(t, consumeKept, consumeKeptCondition)

	remaining := policyNamed(t, sampling.Policies, "consume-remaining-ten-percent")
	if remaining.Type != "and" {
		t.Errorf("consume-remaining-ten-percent type = %q, want %q", remaining.Type, "and")
	}
	consumeRoot := policyNamed(t, remaining.And.SubPolicies, "is-consume-root-for-sample")
	if consumeRoot.Type != "ottl_condition" {
		t.Errorf("is-consume-root-for-sample type = %q, want %q", consumeRoot.Type, "ottl_condition")
	}
	assertSpanCondition(t, consumeRoot, rootCondition)
	tenPercent := policyNamed(t, remaining.And.SubPolicies, "ten-percent")
	if tenPercent.Type != "probabilistic" {
		t.Errorf("ten-percent type = %q, want %q", tenPercent.Type, "probabilistic")
	}
	if tenPercent.Probabilistic.SamplingPercentage != 10 {
		t.Errorf("ten-percent sampling_percentage = %v, want 10", tenPercent.Probabilistic.SamplingPercentage)
	}

	everythingElse := policyNamed(t, sampling.Policies, "everything-else")
	if everythingElse.Type != "not" {
		t.Errorf("everything-else type = %q, want %q", everythingElse.Type, "not")
	}
	if everythingElse.Not.SubPolicy == nil {
		t.Fatal("everything-else declares no not_sub_policy")
	}
	if got := everythingElse.Not.SubPolicy.Name; got != "is-consume-root-for-else" {
		t.Errorf("everything-else sub-policy name = %q, want %q", got, "is-consume-root-for-else")
	}
	if got := everythingElse.Not.SubPolicy.Type; got != "ottl_condition" {
		t.Errorf("everything-else sub-policy type = %q, want %q", got, "ottl_condition")
	}
	assertSpanCondition(t, *everythingElse.Not.SubPolicy, rootCondition)
}
