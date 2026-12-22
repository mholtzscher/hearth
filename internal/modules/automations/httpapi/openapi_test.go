package httpapi_test

import (
	"net/http"
	"testing"
)

// Huma also serves standalone component documents. Compiling those actual
// responses catches pointer rewrites that work only inside /openapi.json.
func TestAutomationStandaloneSchemasResolve(t *testing.T) {
	t.Parallel()
	router := newHTTPScenario(t, nil).router
	for _, name := range []string{
		"AutomationDefinition", "AutomationBody", "AutomationCollectionBody", "AutomationRunBody",
		"AutomationSkipBody", "AutomationHistoryEntryBody", "AutomationHistorySummaryBody", "AutomationHistoryCollectionBody",
	} {
		path := "/schemas/" + name + ".json"
		response := performJSON(router, http.MethodGet, path, "")
		if response.Code != http.StatusOK {
			t.Fatalf("schema %s: %d %s", name, response.Code, response.Body.String())
		}
		schema := compilePublishedSchema(t, exactJSONObject(t, response.Body.String()), "https://hearth.test"+path)
		if err := schema.Validate(map[string]any{}); err == nil {
			t.Fatalf("schema %s accepts missing required fields", name)
		}
	}
}

// The runtime document is the consumer contract, not the embedded schema file.
func TestOpenAPIPublishesStrictCronDefinitionAndScheduleSources(t *testing.T) {
	t.Parallel()
	router := newHTTPScenario(t, nil).router
	document := pageObject(t, restJSON(t, router, "/openapi.json"))
	schemas := document["components"].(map[string]any)["schemas"].(map[string]any)
	definition := schemas["AutomationDefinition"].(map[string]any)
	triggers := definition["properties"].(map[string]any)["triggers"].(map[string]any)
	assertTriggerInputConstraints(t, "OpenAPI", triggers)
	for _, name := range []string{"run", "skip", "historySummary"} {
		properties := publishedSchemaProperties(
			compilePublishedSchema(
				t,
				document,
				"https://hearth.invalid/openapi#/components/schemas/AutomationHistoryEntryBody/$defs/history/$defs/"+name,
			),
		)
		if _, old := properties["source"]; old {
			t.Fatalf("%s still publishes source", name)
		}
		cause := properties["cause"]
		for _, raw := range []string{
			`{"kind":"manual"}`, `{"kind":"schedule"}`,
			`{"kind":"device_fact","fact":{"family":"entity_event","fact_id":"fact","entity_id":"entity","emitted_at":"2026-10-04T10:00:00Z","event_id":"event","name":"pressed"}}`,
		} {
			if err := cause.Validate(exactJSONObject(t, raw)); err != nil {
				t.Errorf("%s rejects Cause %s: %v", name, raw, err)
			}
		}
		legacy := exactJSONObject(
			t,
			`{"kind":"held_state","evidence":{"trigger_id":"held","started_at":"2026-10-04T10:00:00Z","due_at":"2026-10-04T10:01:00Z"}}`,
		)
		if cause.Validate(legacy) == nil {
			t.Errorf("%s accepts a removed cause", name)
		}
		compact := map[string]any{"kind": "sequence"}
		full := exactJSONObject(t, `{"kind":"sequence","evidence":{"trigger_id":"cycle","stages":[
			{"started_at":"2026-10-04T10:00:00Z","due_at":"2026-10-04T10:01:00Z","confirmed_at":"2026-10-04T10:01:00Z"},
			{"started_at":"2026-10-04T10:02:00Z","due_at":"2026-10-04T10:03:00Z","confirmed_at":"2026-10-04T10:03:00Z"}]}}`)
		if (cause.Validate(compact) == nil) != (name == "historySummary") ||
			(cause.Validate(full) == nil) != (name != "historySummary") {
			t.Errorf("%s does not distinguish sequence summary and detail evidence", name)
		}
		if err := cause.Validate(map[string]any{"kind": "manual", "fact": nil}); err == nil {
			t.Errorf("%s accepts contradictory Cause", name)
		}
	}
}

// The manual Run operation must publish an optional, non-nullable, closed body
// schema with one boolean bypass member while Huma keeps validating it.
func TestManualRunOpenAPIPublishesOptionalClosedBypassBody(t *testing.T) {
	t.Parallel()
	openapi := newHTTPScenario(t, nil).api
	document := runtimeOpenAPIMap(t, openapi)

	runOperation := document["paths"].(map[string]any)["/v1/automations/{automation_id}/runs"].(map[string]any)
	operation := runOperation["post"].(map[string]any)
	requestBody, ok := operation["requestBody"].(map[string]any)
	if !ok {
		t.Fatal("manual run operation publishes no request body schema")
	}
	if required, present := requestBody["required"]; present && required != false {
		t.Fatalf("manual run request body required = %v, want optional", required)
	}
	content := requestBody["content"].(map[string]any)
	bodySchema := content["application/json"].(map[string]any)["schema"].(map[string]any)
	schema := compilePublishedSchema(t, bodySchema, "https://hearth.invalid/manual-run")
	if err := schema.Validate(map[string]any{}); err != nil {
		t.Fatalf("manual run rejects empty request object: %v", err)
	}
	if bodySchema["type"] != "object" {
		t.Fatalf("manual run body type = %v, want object", bodySchema["type"])
	}
	if additional, present := bodySchema["additionalProperties"]; !present || additional != false {
		t.Fatalf("manual run body additionalProperties = %v, want false", additional)
	}
	properties := bodySchema["properties"].(map[string]any)
	if len(properties) != 1 {
		t.Fatalf("manual run body properties = %v, want only bypass_conditions", properties)
	}
	bypass := properties["bypass_conditions"].(map[string]any)
	if bypass["type"] != "boolean" {
		t.Fatalf("bypass_conditions type = %v, want boolean", bypass["type"])
	}
	// A non-nullable object schema must not accept the JSON literal null.
	if nullable, present := bodySchema["nullable"]; present && nullable == true {
		t.Fatalf("manual run body is nullable: %v", bodySchema)
	}

	// A blocked manual admission may link to its history entry.
	conflict := operation["responses"].(map[string]any)["409"].(map[string]any)
	conflictContent := conflict["content"].(map[string]any)
	problem := conflictContent["application/problem+json"].(map[string]any)["schema"].(map[string]any)

	problemProperties := problem["properties"].(map[string]any)
	required, _ := problem["required"].([]any)
	for _, member := range []string{"history_id", "history_url"} {
		if _, present := problemProperties[member]; !present || containsOpenAPIValue(required, member) {
			t.Fatalf("409 problem must publish optional %q: %v", member, problem)
		}
	}
}

// Published components must resolve recursive variants and enforce the same
// family-specific shape as the canonical codecs.
func TestOpenAPIPublishesStrictConditionVariants(t *testing.T) {
	t.Parallel()
	openapi := newHTTPScenario(t, nil).api
	document := runtimeOpenAPIMap(t, openapi)

	condition := compilePublishedSchema(
		t,
		document,
		"https://hearth.invalid/openapi#/components/schemas/AutomationRunBody/$defs/definition/$defs/condition",
	)
	leaf := `{"id":"state","kind":"entity_state","entity_id":"entity","value_pointer":"","operator":"eq","operand":null}`
	tree := exactJSONObject(t, `{"id":"root","kind":"all","children":[{"id":"negated","kind":"not","child":`+leaf+`}]}`)
	if err := condition.Validate(tree); err != nil {
		t.Fatal(err)
	}
	if err := condition.Validate(
		map[string]any{"id": "trigger", "kind": "trigger", "trigger_ids": []any{"button"}},
	); err == nil {
		t.Fatal("admission Condition schema accepts branch-only Trigger leaf")
	}
	run := compilePublishedSchema(t, document, "https://hearth.invalid/openapi#/components/schemas/AutomationRunBody")
	decision := publishedSchemaProperties(run)["condition_decision"]
	for _, raw := range []string{
		`{"mode":"not_configured","bypass_requested":false}`,
		`{"mode":"not_evaluated","bypass_requested":false,"snapshot":` + leaf + `}`,
		`{"mode":"bypassed","bypass_requested":true,"snapshot":` + leaf + `}`,
		`{"mode":"evaluated","bypass_requested":false,"snapshot":` + leaf + `,"evaluation":{"evaluated_at":"2026-10-04T10:00:00Z","result":"unknown","nodes":[{"id":"state","kind":"entity_state","result":"unknown","unknown_reason":"entity_missing"}]}}`,
	} {
		if err := decision.Validate(exactJSONObject(t, raw)); err != nil {
			t.Fatalf("decision %s: %v", raw, err)
		}
	}
	if err := decision.Validate(map[string]any{"mode": "not_configured", "bypass_requested": true}); err == nil {
		t.Fatal("decision schema accepts contradictory bypass")
	}
}

func TestOpenAPIAdvertisesIndependentObservationComparisonLimits(t *testing.T) {
	t.Parallel()
	openapi := newHTTPScenario(t, nil).api
	document := runtimeOpenAPIMap(t, openapi)
	trigger := compilePublishedSchema(
		t,
		document,
		"https://hearth.invalid/openapi#/components/schemas/AutomationBody/$defs/definition/properties/triggers/items",
	)
	for _, branch := range trigger.OneOf {
		kind := branch.Properties["kind"]
		if kind == nil || kind.Const == nil || *kind.Const != "observation" {
			continue
		}
		for _, property := range []string{"previous_comparisons", "comparisons"} {
			array := branch.Properties[property]
			if array == nil || array.MaxItems == nil || *array.MaxItems != 8 {
				t.Errorf("observation %s does not publish maxItems 8", property)
			}
		}
		return
	}
	t.Fatal("missing observation Trigger branch")
}

func TestOpenAPIDateTimeConditions(t *testing.T) {
	t.Parallel()
	document := restJSON(t, newHTTPScenario(t, nil).router, "/openapi.json")
	for _, union := range []string{"condition", "branchCondition"} {
		const root = "https://hearth.invalid/openapi#/components/schemas/AutomationDefinition/$defs/"
		schema := compilePublishedSchema(t, document, root+union)
		leaf := exactJSONObject(t, `{"id":"season","kind":"date_time","annual":{"start":"12-01","end":"01-06"}}`)
		if err := schema.Validate(leaf); err != nil {
			t.Fatalf("%s rejects season: %v", union, err)
		}
		delete(leaf, "annual")
		if schema.Validate(leaf) == nil {
			t.Fatalf("%s accepted a date_time Condition without constraints", union)
		}
	}
}
