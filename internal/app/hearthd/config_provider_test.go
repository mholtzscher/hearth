package hearthd_test

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/mholtzscher/hearth/internal/app/hearthd"
	"github.com/mholtzscher/hearth/internal/modules/agent"
)

func TestGoProviderDefaultsAndReasoning(t *testing.T) {
	t.Parallel()
	config := validConfig()
	config.Agent.Provider = agent.ProviderOpenCodeGo
	got := hearthd.NormalizeConfig(config)
	if got.Agent.Model != "deepseek-v4.1-flash" || got.Agent.ReasoningEffort != "" ||
		got.Agent.Provider != agent.ProviderOpenCodeGo {
		t.Fatalf("Go defaults: %+v", got.Agent)
	}
	if config.EffectiveAgentModel() != "deepseek-v4.1-flash" {
		t.Fatal("unnormalized Go config used the OpenAI default")
	}
	for _, effort := range []string{"", "low", "high", "max"} {
		got.Agent.ReasoningEffort = effort
		if err := got.Validate(); err != nil {
			t.Fatalf("Go effort %q: %v", effort, err)
		}
	}
	for _, effort := range []string{"none", "minimal", "medium", "MAX"} {
		got.Agent.ReasoningEffort = effort
		if err := got.Validate(); err == nil {
			t.Fatalf("Go effort %q accepted", effort)
		}
	}
	// Go's Chat Completions endpoint has no OpenAI processing tiers.
	got.Agent.ReasoningEffort = ""
	got.Agent.ServiceTier = "fast"
	if err := got.Validate(); err == nil ||
		err.Error() != "agent.service_tier applies only to the openai provider" {
		t.Fatalf("Go service tier: %v", err)
	}
	config.Agent.Provider = "private-unknown-provider"
	if err := config.Validate(); err == nil || strings.Contains(err.Error(), "private-unknown-provider") {
		t.Fatalf("unknown provider error: %v", err)
	}
}

func TestFireworksProviderDefaultsAndReasoning(t *testing.T) {
	t.Parallel()
	config := validConfig()
	config.Agent.Provider = agent.ProviderFireworks
	got := hearthd.NormalizeConfig(config)
	if got.Agent.Model != agent.DefaultFireworksModel || got.Agent.ReasoningEffort != "" {
		t.Fatalf("Fireworks defaults: %+v", got.Agent)
	}
	for _, effort := range []string{"", "none", "low", "high", "max"} {
		got.Agent.ReasoningEffort = effort
		if err := got.Validate(); err != nil {
			t.Fatalf("Fireworks effort %q: %v", effort, err)
		}
	}
	for _, effort := range []string{"minimal", "medium"} {
		got.Agent.ReasoningEffort = effort
		if err := got.Validate(); err == nil {
			t.Fatalf("Fireworks effort %q accepted", effort)
		}
	}
	got.Agent.ReasoningEffort = ""
	got.Agent.ServiceTier = "fast"
	if err := got.Validate(); err == nil {
		t.Fatal("Fireworks accepted an OpenAI service tier")
	}
}

func TestFireworksCredentialSelection(t *testing.T) {
	t.Setenv("HEARTH_OPENCODE_GO_API_KEY", "other-provider-key")
	t.Setenv("HEARTH_FIREWORKS_API_KEY", " fireworks-key\n")
	config := validConfig()
	config.Agent.Provider = agent.ProviderFireworks
	if key, err := config.LoadAgentAPIKey(); err != nil || key != "fireworks-key" {
		t.Fatal("Fireworks credential was not selected and trimmed")
	}
	t.Setenv("HEARTH_FIREWORKS_API_KEY", "")
	if key, err := config.LoadAgentAPIKey(); key != "" || err == nil ||
		err.Error() != "HEARTH_FIREWORKS_API_KEY is required" {
		t.Fatal("Fireworks credential fell back to another provider")
	}
}

func TestGoCredentialSelectionAndRedaction(t *testing.T) {
	t.Setenv("HEARTH_OPENAI_API_KEY", "other-provider-key")
	t.Setenv("HEARTH_OPENCODE_GO_API_KEY", "  go-secret-key\n")
	config := validConfig()
	config.Agent.Provider = agent.ProviderOpenCodeGo
	key, err := config.LoadAgentAPIKey()
	if err != nil || key != "go-secret-key" {
		t.Fatal("Go credential was not selected and trimmed")
	}
	raw, err := yaml.Marshal(config)
	if err != nil || strings.Contains(string(raw), "go-secret-key") {
		t.Fatal("Go credential entered configuration")
	}
	for _, value := range []string{"", " \t\n"} {
		t.Setenv("HEARTH_OPENCODE_GO_API_KEY", value)
		key, err = config.LoadAgentAPIKey()
		if key != "" || err == nil || err.Error() != "HEARTH_OPENCODE_GO_API_KEY is required" {
			t.Fatal("Go credential fell back to OpenAI or exposed data")
		}
		if err = config.Validate(); err != nil {
			t.Fatalf("static validation read the Go credential: %v", err)
		}
	}
	t.Setenv("HEARTH_OPENAI_API_KEY", "")
	t.Setenv("HEARTH_OPENCODE_GO_API_KEY", "go-secret-key")
	config.Agent.Provider = agent.ProviderOpenAI
	if key, err = config.LoadAgentAPIKey(); key != "" || err == nil ||
		err.Error() != "HEARTH_OPENAI_API_KEY is required" {
		t.Fatal("OpenAI credential fell back to Go")
	}
}
