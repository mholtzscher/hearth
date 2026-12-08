package simulator_test

import (
	"os"
	"path/filepath"
	"reflect"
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
	config, err := loadTestConfig(t, path, "", "")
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
	config, err := loadTestConfig(t, path, "", "")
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

func loadValidationSimulatorExample(t *testing.T) appsimulator.Config {
	t.Helper()
	path := filepath.Join("..", "..", "configs", "scripted.simulator.yaml")
	value, err := loadTestConfig(t, path, "nats://127.0.0.1:4222", "127.0.0.1:8181")
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func TestLoadAgentSkillsEvaluationFixture(t *testing.T) {
	t.Parallel()
	path := filepath.Join("..", "..", "testdata", "agent-skills-eval.simulator.yaml")
	if _, err := loadTestConfig(t, path, "nats://127.0.0.1:4222", "127.0.0.1:8181"); err != nil {
		t.Fatal(err)
	}
}

func TestLoadScriptedExampleFile(t *testing.T) {
	t.Parallel()
	value := loadValidationSimulatorExample(t)
	seen := make(map[string]bool)
	for _, device := range value.Adapters[0].Devices {
		for _, entity := range device.Entities {
			seen[entity.Type] = true
		}
	}
	for _, typeID := range scripted.KnownTypes() {
		if !seen[typeID] {
			t.Errorf("scripted example missing Entity type %s", typeID)
		}
	}
}

func TestScriptedWeatherStationHasCyclingWindDirection(t *testing.T) {
	t.Parallel()
	value := loadValidationSimulatorExample(t)
	var direction *scripted.EntitySpec
	for _, device := range value.Adapters[0].Devices {
		if device.BindingKey != "weather-station" {
			continue
		}
		for _, entity := range device.Entities {
			if entity.Key == "wind-direction" {
				direction = &entity
			}
		}
	}
	if direction == nil {
		t.Fatal("scripted weather station missing wind-direction Entity")
	}
	if direction.Type != "hearth.numericsensor/v1" {
		t.Fatalf("wind direction type = %q, want hearth.numericsensor/v1", direction.Type)
	}
	wantSupport := map[string]any{
		"state": map[string]any{
			"minimum":       0,
			"maximum":       360,
			"unit":          "deg",
			"quantity_kind": "wind_direction",
		},
		"operations": map[string]any{},
	}
	if !reflect.DeepEqual(direction.Support, wantSupport) {
		t.Errorf("wind direction support = %#v, want %#v", direction.Support, wantSupport)
	}
	if direction.Initial != 0 {
		t.Errorf("initial wind direction = %v, want 0", direction.Initial)
	}
	if direction.Outputs == nil || direction.Outputs.Interval <= 0 || len(direction.Outputs.Values) < 2 {
		t.Fatalf("wind direction must cycle through multiple readings: %+v", direction.Outputs)
	}
	if reflect.DeepEqual(direction.Outputs.Values[0], direction.Outputs.Values[1]) {
		t.Error("wind direction output readings must vary")
	}
}

// The checked-in simulator stack must load its five scripted Function presets
// through production validation, so an agent can validate every terminal status
// and one held invocation without editing YAML.
func TestLoadScriptedExampleFunctions(t *testing.T) {
	t.Parallel()
	value := loadValidationSimulatorExample(t)
	keys := make(map[string]bool)
	for _, function := range value.Adapters[0].Functions {
		keys[function.Key] = true
	}
	for _, key := range []string{"inspect", "fail", "not-executed", "unknown", "hold"} {
		if !keys[key] {
			t.Errorf("scripted example missing Function %s", key)
		}
	}
	if len(value.Adapters[0].Functions) != 5 {
		t.Fatalf("scripted example Functions = %d, want 5", len(value.Adapters[0].Functions))
	}
}

func TestSimulatorTransportOverridesBeforeValidation(t *testing.T) {
	t.Parallel()
	path := filepath.Join("..", "..", "configs", "scripted.simulator.yaml")
	config, err := loadTestConfig(t, path, "nats://127.0.0.1:4282", "127.0.0.1:8241")
	if err != nil {
		t.Fatal(err)
	}
	if config.NATSURL != "nats://127.0.0.1:4282" || config.ControlAddr != "127.0.0.1:8241" ||
		len(config.Adapters) != 5 {
		t.Fatalf("simulator scenario changed while overriding transport: %+v", config)
	}
	if _, invalidErr := loadTestConfig(t, path, "", "0.0.0.0:8241"); invalidErr == nil {
		t.Fatal("override bypassed loopback-only control validation")
	}
}

func TestScriptedExampleDevicesStayHealthy(t *testing.T) {
	t.Parallel()
	value := loadValidationSimulatorExample(t)
	if len(value.Adapters) != 5 || value.Adapters[0].AdapterID != "sim-healthy" {
		t.Fatalf("expected five isolated Adapters starting with sim-healthy: %+v", value.Adapters)
	}
	healthyKeys := map[string]bool{
		"hallway-thermostat":     true,
		"simulated-garage-door":  true,
		"simulated-air-purifier": true,
		"simulated-light":        true, "simulated-button": true, "simulated-forecast": true,
		"simulated-allergy-outlook": true,
		"simulated-climate":         true, "simulated-plug": true,
		"living-room-sensor": true, "kitchen-sensor": true, "office-sensor": true,
		"bedroom-sensor": true, "nursery-sensor": true, "garage-sensor": true,
		"outdoor-sensor": true, "freezer-sensor": true,
		"kitchen-metered-plug": true, "office-metered-plug": true,
		"air-quality-monitor": true, "weather-station": true,
		"hallway-light": true, "bedside-light": true,
		"kitchen-white-light": true, "living-room-color-light": true,
		"diagnostic-patterns": true, "diagnostic-ranges": true,
	}
	for _, device := range value.Adapters[0].Devices {
		if !healthyKeys[device.BindingKey] {
			t.Errorf("unexpected Device %s in healthy simulator", device.BindingKey)
			continue
		}
		delete(healthyKeys, device.BindingKey)
		if device.Health != "" && device.Health != "healthy" {
			t.Errorf("scripted device %s is not healthy: %s", device.BindingKey, device.Health)
		}
		if device.OmitAvailabilityWhenUnhealthy {
			t.Errorf("scripted device %s omits availability", device.BindingKey)
		}
		for _, entity := range device.Entities {
			checkHealthySimulatorEntity(t, device.BindingKey, entity)
		}
	}
	for key := range healthyKeys {
		t.Errorf("scripted example missing healthy Device %s", key)
	}
}

//nolint:gocognit // Verify every role, support shape, and command policy in one fixture.
func TestScriptedAirPurifierMatchesLevoitRoles(t *testing.T) {
	t.Parallel()
	config := loadValidationSimulatorExample(t)
	var purifier *scripted.DeviceSpec
	for _, device := range config.Adapters[0].Devices {
		if device.BindingKey == "simulated-air-purifier" {
			purifier = &device
			break
		}
	}
	if purifier == nil || purifier.Kind != "air-purifier" || len(purifier.Entities) != 7 {
		t.Fatalf("air purifier = %+v, want air-purifier with seven Entities", purifier)
	}
	wants := map[string]struct {
		name, typeID string
		state        map[string]any
		initial      any
		writable     bool
	}{
		"power":      {"Power", "hearth.power/v1", map[string]any{}, true, true},
		"display":    {"Display", "hearth.power/v1", map[string]any{}, true, true},
		"child-lock": {"Child lock", "hearth.power/v1", map[string]any{}, false, true},
		"mode": {
			"Mode",
			"hearth.enumsetting/v1",
			map[string]any{"choices": []any{"manual", "auto", "sleep"}},
			"auto",
			true,
		},
		"fan-level": {
			"Manual fan level",
			"hearth.enumsetting/v1",
			map[string]any{"choices": []any{"1", "2", "3", "4"}},
			"2",
			true,
		},
		"pm25": {
			"PM2.5",
			"hearth.numericsensor/v1",
			map[string]any{
				"minimum": 0, "maximum": 1000, "unit": "µg/m³", "quantity_kind": "particulate_matter",
				"scale": map[string]any{"standard": "epa_pm25_2024"},
			},
			6,
			false,
		},
		"filter-life": {
			"Filter life",
			"hearth.numericsensor/v1",
			map[string]any{"minimum": 0, "maximum": 100, "unit": "%"},
			82,
			false,
		},
	}
	for _, entity := range purifier.Entities {
		want, ok := wants[entity.Key]
		if !ok {
			t.Errorf("unexpected or duplicate Entity %s", entity.Key)
			continue
		}
		operations := map[string]any{}
		if want.writable {
			operations["set"] = map[string]any{}
			command, found := entity.Commands["set"]
			if !found || command.Behavior != scripted.CommandBehaviorAcceptPublish || command.ApplyParameters == nil ||
				!*command.ApplyParameters {
				t.Errorf("%s set behavior = %+v", entity.Key, command)
			}
		} else if len(entity.Commands) != 0 {
			t.Errorf("%s has unexpected Commands: %+v", entity.Key, entity.Commands)
		}
		if entity.Name != want.name || entity.Type != want.typeID || !reflect.DeepEqual(entity.Initial, want.initial) ||
			!reflect.DeepEqual(entity.Support, map[string]any{"state": want.state, "operations": operations}) {
			t.Errorf("%s Entity = %+v, want %+v", entity.Key, entity, want)
		}
		if entity.Key == "pm25" && (entity.Outputs == nil || time.Duration(entity.Outputs.Interval) != 20*time.Second ||
			!reflect.DeepEqual(entity.Outputs.Values, []any{6, 7, 12, 38, 9})) {
			t.Errorf("PM2.5 outputs = %+v", entity.Outputs)
		}
		delete(wants, entity.Key)
	}
	if len(wants) != 0 {
		t.Errorf("missing purifier Entities: %v", wants)
	}
}

func checkHealthySimulatorEntity(t *testing.T, bindingKey string, entity scripted.EntitySpec) {
	t.Helper()
	if entity.Available != nil && !*entity.Available {
		t.Errorf("scripted entity %s/%s is unavailable", bindingKey, entity.Key)
	}
	for operation, command := range entity.Commands {
		if entity.Type == "hearth.cover/v1" && operation == "stop" &&
			command.Behavior == scripted.CommandBehaviorAcceptSilent {
			continue
		}
		if command.Behavior != "" && command.Behavior != "accept-and-publish" {
			t.Errorf("scripted command %s/%s/%s does not publish an outcome",
				bindingKey, entity.Key, operation)
		}
	}
}

// Each fault Adapter isolates one fault, so every Device under it must exhibit
// that fault: a rejecting or timeout Device whose Entity published an outcome
// would make a fault check pass for the wrong reason.
func TestFaultExampleDevices(t *testing.T) {
	t.Parallel()
	value := loadValidationSimulatorExample(t)
	seen := make(map[string][]scripted.DeviceSpec)
	for _, entry := range value.Adapters[1:] {
		if len(entry.Devices) == 0 {
			t.Errorf("fault Adapter %s has no Devices", entry.AdapterID)
		}
		seen[entry.AdapterID] = entry.Devices
	}
	for _, key := range []string{"sim-unhealthy", "sim-rejecting", "sim-timeout", "sim-unavailable"} {
		if _, ok := seen[key]; !ok {
			t.Errorf("scripted example missing fault Adapter %s", key)
		}
	}
	for _, device := range seen["sim-unhealthy"] {
		if device.Health != "unhealthy:hearth.external_system_unavailable" || !device.OmitAvailabilityWhenUnhealthy {
			t.Errorf("unhealthy Device %s does not report unhealthy with omitted availability", device.BindingKey)
		}
	}
	checkFaultCommands(t, seen["sim-rejecting"], "reject")
	checkFaultCommands(t, seen["sim-timeout"], "accept-no-publish")
	for _, device := range seen["sim-unavailable"] {
		if device.Entities[0].Available == nil || *device.Entities[0].Available ||
			!device.Entities[0].Commands["set"].MarkAvailable {
			t.Errorf("unavailable Device %s does not start unavailable and repair on set", device.BindingKey)
		}
	}
}

// checkFaultCommands requires every Entity of every Device to give set the fault's behavior.
func checkFaultCommands(t *testing.T, devices []scripted.DeviceSpec, behavior string) {
	t.Helper()
	for _, device := range devices {
		for _, entity := range device.Entities {
			if got := entity.Commands["set"].Behavior; got != behavior {
				t.Errorf("fault Device %s/%s set behavior = %q, want %q", device.BindingKey, entity.Key, got, behavior)
			}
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
	value, err := loadTestConfig(t, path, "", "")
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
	value, err := loadTestConfig(t, path, "", "")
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
func loadTestConfig(t *testing.T, path, natsURL, controlAddr string) (appsimulator.Config, error) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		return appsimulator.Config{}, err
	}
	var config appsimulator.Config
	if err = yaml.Unmarshal(data, &config); err != nil {
		return appsimulator.Config{}, err
	}
	if natsURL != "" {
		config.NATSURL = natsURL
	}
	if controlAddr != "" {
		config.ControlAddr = controlAddr
	}
	return config, config.Validate()
}
