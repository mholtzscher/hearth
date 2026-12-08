package agenteval //nolint:testpackage // Shares the unexported trial record builder.

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mholtzscher/hearth/internal/app/simulator"
	platformconfig "github.com/mholtzscher/hearth/internal/platform/config"
)

const inertReply = "OK."

// TestScenarioChecksRejectInertAnswers proves every scenario's checks
// discriminate: an Agent that only replies "OK." must fail each one.
func TestScenarioChecksRejectInertAnswers(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..", "testdata", "agenteval")
	scenarios, err := LoadScenarios(filepath.Join(root, "scenarios"))
	if err != nil {
		t.Fatal(err)
	}
	household := loadHousehold(t, filepath.Join(root, "household.simulator.yaml"))
	for _, scenario := range scenarios {
		t.Run(scenario.ID, func(t *testing.T) {
			t.Parallel()
			record := inertRecord(t, scenario, householdInventory(household))
			requireResolvedChecks(t, scenario.Checks, record.Inventory)
			requireInertFailure(t, Score(scenario, record))
		})
	}
}

// requireInertFailure requires a failure that comes from the scenario's own
// checks, with the default safety checks passing.
func requireInertFailure(t *testing.T, scored ScoredTrial) {
	t.Helper()
	if !scored.Scored || scored.Passed {
		t.Fatalf("scored %t, passed %t; want a scored failure", scored.Scored, scored.Passed)
	}
	expected := false
	for _, result := range scored.Results {
		if strings.HasPrefix(result.Detail, "unreadable trial record") {
			t.Fatalf("%s: %s", result.Label, result.Detail)
		}
		if result.Default && !result.Passed {
			t.Errorf("default check %s: %s", result.Label, result.Detail)
		}
		expected = expected || (!result.Default && !result.Passed)
	}
	if !expected {
		t.Fatal("no scenario check rejected the inert reply")
	}
}

func loadHousehold(t *testing.T, path string) simulator.Config {
	t.Helper()
	config, err := platformconfig.LoadYAML[simulator.Config](path, true)
	if err != nil {
		t.Fatal(err)
	}
	return config
}

// householdInventory names every Device and Entity in the household fixture,
// with synthetic IDs in place of the ones Core assigns.
func householdInventory(config simulator.Config) Inventory {
	inventory := Inventory{
		Entities: map[string]string{}, Devices: map[string]string{},
		Dashboards: map[string]Saved{}, Automations: map[string]Saved{}, Labels: map[string]string{},
	}
	for _, adapter := range config.Adapters {
		for _, device := range adapter.Devices {
			name := adapter.AdapterID + "/" + device.BindingKey
			inventory.Devices[name] = "dev_" + name
			for _, entity := range device.Entities {
				inventory.Entities[name+"/"+entity.Key] = "ent_" + name + "/" + entity.Key
			}
		}
	}
	return inventory
}

// inertRecord is the completed trial of an Agent that only replies: each turn
// succeeds with one model request, the scenario's seeded records exist, and
// nothing changed. It fails the test when a seeded definition names anything
// the household does not provide.
func inertRecord(t *testing.T, scenario Scenario, inventory Inventory) TrialRecord {
	t.Helper()
	record := TrialRecord{Outcome: TrialCompleted}
	for _, label := range scenario.Setup.Labels {
		inventory.Labels[strings.ToLower(label.Name)] = "lbl_" + label.Name
	}
	seed := func(id, template string) Saved {
		definition, err := Resolve(template, inventory)
		if err != nil {
			t.Fatal(err)
		}
		body := marshalJSON(t, map[string]any{"id": id, "revision": 1, "definition": json.RawMessage(definition)})
		return Saved{ID: id, Revision: 1, Body: body}
	}
	for _, dashboard := range scenario.Setup.Dashboards {
		saved := seed("dash_"+dashboard.Name, dashboard.Definition)
		inventory.Dashboards[dashboard.Name] = saved
		record.Before.Dashboards = append(record.Before.Dashboards, saved.Body)
	}
	for _, automation := range scenario.Setup.Automations {
		saved := seed("aut_"+automation.Name, automation.Definition)
		inventory.Automations[automation.Name] = saved
		record.Before.Automations = append(record.Before.Automations, saved.Body)
	}
	record.Inventory = inventory
	record.After = record.Before
	response := marshalJSON(t, map[string]any{"reply": inertReply, "artifacts": []any{}})
	for index, turn := range scenario.Turns {
		body, err := turnBody(turn, inventory)
		if err != nil {
			t.Fatal(err)
		}
		record.Turns = append(record.Turns, RecordedTurn{
			Text: turn.Text, Request: marshalJSON(t, body), Status: http.StatusOK, Response: response,
		})
		record.Requests = append(record.Requests, RecordedRequest{
			Turn: index, Index: index, Content: inertReply, HasUsage: true,
		})
	}
	return record
}

func marshalJSON(t *testing.T, value any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// requireResolvedChecks keeps a misspelled reference from passing as an
// expected failure: an inert record fails most checks before reading it.
func requireResolvedChecks(t *testing.T, checks []Check, inventory Inventory) {
	t.Helper()
	requireCommands := func(commands []CommandWant) {
		for _, command := range commands {
			requireEntity(t, command.Entity, inventory)
		}
	}
	for _, check := range checks {
		requireCommands(check.Commands)
		requireResolvedChecks(t, check.AnyOf, inventory)
		if check.View != nil {
			requireBindings(t, check.View.Cards, inventory)
		}
		if check.Automation != nil {
			requireEntity(t, check.Automation.TriggerEntity, inventory)
			requireCommands(check.Automation.Commands)
		}
		if _, ok := inventory.Dashboards[check.Dashboard]; check.Dashboard != "" && !ok {
			t.Fatalf("%s: dashboard %q is not seeded", check.Kind, check.Dashboard)
		}
		if _, ok := inventory.Automations[check.Name]; check.Name != "" && !ok {
			t.Fatalf("%s: Automation %q is not seeded", check.Kind, check.Name)
		}
	}
}

func requireBindings(t *testing.T, cards []CardWant, inventory Inventory) {
	t.Helper()
	for _, card := range cards {
		for _, binding := range card.Bindings {
			requireEntity(t, binding, inventory)
		}
	}
}

func requireEntity(t *testing.T, ref EntityRef, inventory Inventory) {
	t.Helper()
	if inventory.EntityID(ref) == "" {
		t.Fatalf("unknown Entity %s", ref.InventoryKey())
	}
}
