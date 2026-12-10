package simulator_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/mholtzscher/hearth/sdk/adapter/adaptertest/scripted"
	appsimulator "github.com/mholtzscher/hearth/simulator/app"
	simscripted "github.com/mholtzscher/hearth/simulator/scripted"
)

func scriptedConfig() appsimulator.Config {
	return appsimulator.Config{
		NATSURL: "nats://127.0.0.1:4222",
		Adapters: []appsimulator.ScriptedAdapterConfig{{AdapterID: "simulator", Devices: []scripted.DeviceSpec{{
			BindingKey: "simulated-light",
			Name:       "Simulated light",
			Kind:       "light",
			Entities: []scripted.EntitySpec{
				{
					Key:  "power",
					Name: "Power",
					Type: "hearth.power/v1",
					Support: map[string]any{
						"state":      map[string]any{},
						"operations": map[string]any{"set": map[string]any{}},
					},
					Initial: true,
				},
			},
		}}}},
	}
}

func TestScriptedConfigValidates(t *testing.T) {
	t.Parallel()
	if err := scriptedConfig().Validate(); err != nil {
		t.Fatalf("valid scripted config rejected: %v", err)
	}
}

func TestConfigRequiresDevicesNotificationsOrFunctions(t *testing.T) {
	t.Parallel()
	config := appsimulator.Config{
		NATSURL:  "nats://127.0.0.1:4222",
		Adapters: []appsimulator.ScriptedAdapterConfig{{AdapterID: "simulator"}},
	}
	if err := config.Validate(); err == nil {
		t.Fatal("config without Devices, destinations, or functions accepted, want an error")
	}
}

// App validation protects config composition (including notification-only
// Adapters); behavior policy and concurrency are tested at their runtime owner.
func TestConfigNotificationDestinations(t *testing.T) {
	t.Parallel()
	for name, mutate := range map[string]func(*appsimulator.Config){
		"duplicate keys": func(c *appsimulator.Config) {
			c.Adapters[0].Notifications = append(c.Adapters[0].Notifications, c.Adapters[0].Notifications[0])
		},
		"invalid outcome pair": func(c *appsimulator.Config) {
			c.Adapters[0].Notifications[0].Outcome = "not_sent"
			c.Adapters[0].Notifications[0].ReasonCode = "provider_error"
		},
		"invalid key": func(c *appsimulator.Config) { c.Adapters[0].Notifications[0].Key = "Bad.Key" },
		"blank name":  func(c *appsimulator.Config) { c.Adapters[0].Notifications[0].Name = " " },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			config := scriptedConfig()
			config.Adapters[0].Notifications = []simscripted.NotificationSpec{{Key: "alerts", Name: "Alerts"}}
			mutate(&config)
			if err := config.Validate(); err == nil || !strings.Contains(err.Error(), "notifications[") {
				t.Fatalf("invalid notification config error = %v", err)
			}
		})
	}
	path := filepath.Join(t.TempDir(), "notifications.yaml")
	data := `nats_url: nats://127.0.0.1:4222
adapters:
  - adapter_id: notifications-only
    notifications:
      - key: alerts
        name: Alerts
        hold: true
      - key: rejecting
        name: Rejected alerts
        outcome: rejected
        reason_code: provider_rejected
`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	config, err := loadTestConfig(t, path)
	if err != nil {
		t.Fatal(err)
	}
	if len(config.Adapters[0].Devices) != 0 || len(config.Adapters[0].Notifications) != 2 ||
		!config.Adapters[0].Notifications[0].Hold || config.Adapters[0].Notifications[1].ReasonCode != "provider_rejected" {
		t.Fatalf("loaded destinations = %+v", config.Adapters[0])
	}
}

// App validation protects function-only Adapters and reports invalid function
// entries under their configured index; runtime policy stays with its owner.
func TestConfigAdapterFunctions(t *testing.T) {
	t.Parallel()
	outputSchema := map[string]any{
		"type": "object", "required": []any{"ready"},
		"properties": map[string]any{"ready": map[string]any{"type": "boolean"}},
	}
	base := func() []simscripted.FunctionSpec {
		return []simscripted.FunctionSpec{{
			Key: "inspect", Description: "Inspect",
			InputSchema: map[string]any{"type": "object"}, OutputSchema: outputSchema,
			Result: map[string]any{"ready": true},
		}}
	}
	for name, mutate := range map[string]func(*appsimulator.Config){
		"duplicate keys": func(c *appsimulator.Config) {
			c.Adapters[0].Functions = append(c.Adapters[0].Functions, c.Adapters[0].Functions[0])
		},
		"invalid key":     func(c *appsimulator.Config) { c.Adapters[0].Functions[0].Key = "Bad.Key" },
		"missing schema":  func(c *appsimulator.Config) { c.Adapters[0].Functions[0].InputSchema = nil },
		"invalid result":  func(c *appsimulator.Config) { c.Adapters[0].Functions[0].Result = map[string]any{"other": true} },
		"invalid outcome": func(c *appsimulator.Config) { c.Adapters[0].Functions[0].Outcome = "finished" },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			config := scriptedConfig()
			config.Adapters[0].Functions = base()
			mutate(&config)
			if err := config.Validate(); err == nil || !strings.Contains(err.Error(), "functions[") {
				t.Fatalf("invalid function config error = %v", err)
			}
		})
	}
	path := filepath.Join(t.TempDir(), "functions.yaml")
	data := `nats_url: nats://127.0.0.1:4222
adapters:
  - adapter_id: functions-only
    functions:
      - key: inspect
        description: Echo the arguments
        input_schema: {type: object, additionalProperties: true}
        output_schema: {type: object, additionalProperties: true}
        echo_arguments: true
      - key: hold
        description: Hold until released
        timeout_ms: 30000
        input_schema: {type: object}
        output_schema: {type: object}
        hold: true
`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	config, err := loadTestConfig(t, path)
	if err != nil {
		t.Fatal(err)
	}
	functions := config.Adapters[0].Functions
	if len(config.Adapters[0].Devices) != 0 || len(config.Adapters[0].Notifications) != 0 || len(functions) != 2 {
		t.Fatalf("loaded functions = %+v", config.Adapters[0])
	}
	if functions[0].TimeoutMS != 0 || !functions[0].EchoArguments || functions[1].TimeoutMS != 30000 ||
		!functions[1].Hold {
		t.Fatalf("loaded function fields = %+v", functions)
	}
}

// TestConfigValidateRejectsInvalidScriptedValues protects fail-fast config
// load: a Device whose support, initial, or outputs value does not match its
// Entity type schema must be rejected by Validate, which runs before the
// simulator connects to NATS. It fails if Validate only checks structure and
// defers value schemas to scripted.New after the connection is established.
func TestConfigValidateRejectsInvalidScriptedValues(t *testing.T) {
	t.Parallel()
	cases := map[string]func(*appsimulator.Config){
		"invalid initial value": func(config *appsimulator.Config) {
			config.Adapters[0].Devices[0].Entities[0].Initial = "on"
		},
		"invalid outputs value": func(config *appsimulator.Config) {
			config.Adapters[0].Devices[0].Entities[0].Outputs = &scripted.OutputsSpec{
				Interval: scripted.Duration(5 * time.Second),
				Values:   []any{true, "on"},
			}
		},
		"invalid support": func(config *appsimulator.Config) {
			config.Adapters[0].Devices[0].Entities[0].Support = map[string]any{
				"state":      map[string]any{},
				"operations": map[string]any{"set": "yes"},
			}
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			config := scriptedConfig()
			mutate(&config)
			err := config.Validate()
			if err == nil {
				t.Fatalf("config with %s accepted by Validate, want an error before startup", name)
			}
			// The index points the reader at the offending Device in the file.
			if !strings.Contains(err.Error(), "devices[0]") {
				t.Fatalf("Validate error %q does not name devices[0]", err)
			}
		})
	}
}

func TestConfigValidatesControlAddr(t *testing.T) {
	t.Parallel()
	for _, addr := range []string{"127.0.0.1:8181", "[::1]:8181", "localhost:8181"} {
		config := scriptedConfig()
		config.ControlAddr = addr
		if err := config.Validate(); err != nil {
			t.Fatalf("loopback control_addr %q rejected: %v", addr, err)
		}
	}
	for _, addr := range []string{"0.0.0.0:8181", "192.168.1.10:8181", "127.0.0.1", "127.0.0.1:0", "example.com:8181"} {
		config := scriptedConfig()
		config.ControlAddr = addr
		if err := config.Validate(); err == nil {
			t.Fatalf("control_addr %q accepted, want loopback-only", addr)
		}
	}
}

// TestLoadConfigAcceptsFaultPrimitiveKeys protects the strict config loader's
// knowledge of the fault-primitive YAML keys: the loader rejects unknown
// fields, so a missing yaml tag would fail to load a valid file. It also shows
// the negative source offset and the omit/unavailable/repair combination pass
// config validation end to end.
func TestLoadConfigAcceptsFaultPrimitiveKeys(t *testing.T) {
	t.Parallel()
	yaml := `nats_url: nats://127.0.0.1:4222
adapters:
  - adapter_id: simulator
    devices:
      - binding_key: simulated-broken
        name: Simulated broken
        kind: sensor
        health: "unhealthy:hearth.external_system_unavailable"
        omit_availability_when_unhealthy: true
        entities:
          - key: temperature
            name: Temperature
            type: hearth.temperature/v1
            support: {state: {}, operations: {}}
            initial: 20000
            source_time_offset: -24h
            received_time_offset: +2m
      - binding_key: simulated-light
        name: Simulated light
        kind: light
        entities:
          - key: power
            name: Power
            type: hearth.power/v1
            support: {state: {}, operations: {set: {}}}
            initial: true
            available: false
            availability_reason: adapter.simulated-light.entity_unavailable
            commands: {set: {behavior: accept-and-publish, mark_available: true}}
`
	path := filepath.Join(t.TempDir(), "simulator.yaml")
	if writeErr := os.WriteFile(path, []byte(yaml), 0o600); writeErr != nil {
		t.Fatal(writeErr)
	}
	value, err := loadTestConfig(t, path)
	if err != nil {
		t.Fatal(err)
	}
	devices := value.Adapters[0].Devices
	if !devices[0].OmitAvailabilityWhenUnhealthy {
		t.Fatal("omit_availability_when_unhealthy did not load")
	}
	sensor := devices[0].Entities[0]
	if got := time.Duration(sensor.SourceTimeOffset); got != -24*time.Hour {
		t.Fatalf("source_time_offset = %s, want -24h", got)
	}
	if got := time.Duration(sensor.ReceivedTimeOffset); got != 2*time.Minute {
		t.Fatalf("received_time_offset = %s, want 2m", got)
	}
	behavior := devices[1].Entities[0].Commands["set"]
	if !behavior.MarkAvailable {
		t.Fatal("mark_available did not load")
	}
}

func TestLoadScriptedExampleConfig(t *testing.T) {
	t.Parallel()
	yaml := `nats_url: nats://127.0.0.1:4222
control_addr: 127.0.0.1:8181
adapters:
  - adapter_id: simulator
    devices:
      - binding_key: simulated-light
        name: Simulated light
        kind: light
        entities:
          - key: power
            name: Power
            type: hearth.power/v1
            support: {state: {}, operations: {set: {}}}
            initial: true
            outputs: {interval: 5s, values: [true, false]}
            commands: {set: {behavior: accept-and-publish}}
`
	path := filepath.Join(t.TempDir(), "simulator.yaml")
	if writeErr := os.WriteFile(path, []byte(yaml), 0o600); writeErr != nil {
		t.Fatal(writeErr)
	}
	value, err := loadTestConfig(t, path)
	if err != nil {
		t.Fatal(err)
	}
	devices := value.Adapters[0].Devices
	if len(devices) != 1 || len(devices[0].Entities) != 1 {
		t.Fatalf("loaded devices = %+v, want one Device with one Entity", devices)
	}
	entity := devices[0].Entities[0]
	if entity.Outputs == nil || len(entity.Outputs.Values) != 2 {
		t.Fatalf("loaded outputs = %+v, want two scripted values", entity.Outputs)
	}
	if _, newErr := scripted.New(nil, devices); newErr == nil {
		t.Fatal("scripted.New with nil Session succeeded, want an error")
	}
}

// loadTestConfig decodes fixtures for app validation tests; production loading lives in the CLI.
func loadTestConfig(t *testing.T, path string) (appsimulator.Config, error) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		return appsimulator.Config{}, err
	}
	var config appsimulator.Config
	if err = yaml.Unmarshal(data, &config); err != nil {
		return appsimulator.Config{}, err
	}
	return config, config.Validate()
}
