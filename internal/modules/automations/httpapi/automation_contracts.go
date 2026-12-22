//nolint:goconst // Canonical schema keywords and definition names stay literal.
package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

// automationOutputSchema bundles both contracts under local definitions so HTTP
// schema consumers can resolve recursive output without fetching a schema URN.
func automationOutputSchema(name string) map[string]any {
	const maxSequenceStatuses = 32
	const maxSequenceStage = 8

	definition := outputSchemaDocument(automations.AutomationDefinitionSchema())
	history := outputSchemaDocument(automations.AutomationHistorySchema())
	delete(definition, "$id")
	delete(history, "$id")
	relocateOutputReferences(definition, "#/$defs/definition", "#/$defs/definition")
	relocateOutputReferences(history, "#/$defs/history", "#/$defs/definition")
	definitions := map[string]any{"definition": definition, "history": history}
	definitions["automation"] = automationRecordSchema("#/$defs/definition")
	if name == "automation" {
		record := outputSchemaObject(definitions, "automation")
		outputSchemaObject(record, "properties")["sequence_statuses"] = map[string]any{
			"type": "array", "minItems": 1, "maxItems": maxSequenceStatuses,
			"items": map[string]any{
				"type": "object", "additionalProperties": false, "required": []string{"trigger_id", "stage"},
				"properties": map[string]any{
					"trigger_id": map[string]any{"$ref": "#/$defs/history/$defs/slug"},
					"stage":      map[string]any{"type": "integer", "minimum": 1, "maximum": maxSequenceStage},
					"rearming":   map[string]any{"type": "boolean", "const": true},
					"due_at":     map[string]any{"$ref": "#/$defs/history/$defs/time"},
					"deadline":   map[string]any{"$ref": "#/$defs/history/$defs/time"},
				},
			},
		}
	}
	definitions["automationCollection"] = outputPageSchema("#/$defs/automation")
	collection := outputPageSchema("#/$defs/history/$defs/historySummary")
	if name == "historySummary" || name == "historyCollection" {
		extendActivitySchemas(history, collection)
	}
	definitions["historyCollection"] = collection
	ref := "#/$defs/history/$defs/" + name
	switch name {
	case "automation", "automationCollection", "historyCollection", "definition":
		ref = "#/$defs/" + name
	case "trigger":
		ref = "#/$defs/definition/properties/triggers/items"
	case "step", "condition", "branchCondition":
		ref = "#/$defs/definition/$defs/" + name
	}
	return map[string]any{"type": "object", "$ref": ref, "$defs": definitions}
}

// Extend only the HTTP copy of the closed summary contract. MCP shares the
// canonical document but does not expose Activity evidence or counts.
func extendActivitySchemas(history, collection map[string]any) {
	summary := outputSchemaObject(outputSchemaObject(history, "$defs"), "historySummary")
	properties := outputSchemaObject(summary, "properties")
	properties["started_at"] = map[string]any{"$ref": "#/$defs/history/$defs/time"}
	properties["completed_at"] = map[string]any{"$ref": "#/$defs/history/$defs/time"}
	properties["context"] = map[string]any{
		"enum": []string{"command_failed", "waiting", "core_stopping", "core_restarted", "executor_fault"},
	}
	summary["if"] = map[string]any{"properties": map[string]any{"kind": map[string]any{"const": "skip"}}}
	summary["then"] = map[string]any{"properties": map[string]any{
		"started_at": false, "completed_at": false, "context": false,
	}}

	filters := []string{"all", "problems", "completed", "skipped", "running"}
	counts := make(map[string]any, len(filters))
	for _, filter := range filters {
		counts[filter] = map[string]any{"type": "integer", "minimum": 0}
	}
	outputSchemaObject(collection, "properties")["counts"] = map[string]any{
		"type": "object", "additionalProperties": false, "required": filters, "properties": counts,
	}
}

func outputSchemaObject(parent map[string]any, key string) map[string]any {
	object, ok := parent[key].(map[string]any)
	if !ok {
		panic("missing automation output schema object: " + key)
	}
	return object
}

func automationRecordSchema(definitionRef string) map[string]any {
	return map[string]any{
		"type": "object", "additionalProperties": false,
		"required": []string{"id", "revision", "created_at", "updated_at", "definition"},
		"properties": map[string]any{
			"id":         map[string]any{"type": "string", "minLength": 1},
			"revision":   map[string]any{"type": "integer", "minimum": 1},
			"created_at": map[string]any{"type": "string", "format": "date-time"},
			"updated_at": map[string]any{"type": "string", "format": "date-time"},
			"definition": map[string]any{"$ref": definitionRef},
		},
	}
}

func outputPageSchema(itemRef string) map[string]any {
	return map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"items"},
		"properties": map[string]any{
			"items": map[string]any{
				"type":  "array",
				"items": map[string]any{"$ref": itemRef},
			},
			"next_cursor": map[string]any{"type": "string"},
		},
	}
}

func outputSchemaDocument(raw json.RawMessage) map[string]any {
	var document map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&document); err != nil {
		panic(fmt.Errorf("decode automation output schema: %w", err))
	}
	return document
}

// These canonical documents contain no instance-valued $ref members. Their
// references target either their own root or the definition document.
func relocateOutputReferences(node any, localRoot, definitionRoot string) {
	switch value := node.(type) {
	case map[string]any:
		if ref, ok := value["$ref"].(string); ok {
			switch {
			case ref == "#":
				value["$ref"] = localRoot
			case strings.HasPrefix(ref, "#/"):
				value["$ref"] = localRoot + strings.TrimPrefix(ref, "#")
			case strings.HasPrefix(ref, "urn:hearth:schema:automation-definition:v1"):
				value["$ref"] = definitionRoot + strings.TrimPrefix(strings.TrimPrefix(ref,
					"urn:hearth:schema:automation-definition:v1"), "#")
			}
		}
		for _, child := range value {
			relocateOutputReferences(child, localRoot, definitionRoot)
		}
	case []any:
		for _, child := range value {
			relocateOutputReferences(child, localRoot, definitionRoot)
		}
	}
}

// publishOutputSchemas supplies canonical components before Huma registers
// handlers, so reflection and response transforms cannot replace their unions.
func publishOutputSchemas(api huma.API) {
	components := api.OpenAPI().Components.Schemas.Map()
	for bodyType, name := range map[reflect.Type]string{
		reflect.TypeFor[AutomationBody](): "automation", reflect.TypeFor[AutomationCollectionBody](): "automationCollection",
		reflect.TypeFor[AutomationRunBody](): "run", reflect.TypeFor[AutomationSkipBody](): "skip",
		reflect.TypeFor[AutomationHistoryEntryBody](): "historyEntry", reflect.TypeFor[AutomationHistorySummaryBody](): "historySummary",
		reflect.TypeFor[AutomationHistoryCollectionBody](): "historyCollection",
	} {
		component := bodyType.Name()
		api.OpenAPI().Components.Schemas.Schema(bodyType, true, component)
		// Give each bundle a resource base: local references then work both in
		// OpenAPI and when Huma serves the component at /schemas/{name}. Huma's
		// standalone rewrite cannot preserve nested component-pointer fragments.
		document := automationOutputSchema(name)
		document["$id"] = "urn:hearth:schema:automation-response:" + name + ":v1"
		components[component] = &huma.Schema{Extensions: document}
	}
}
