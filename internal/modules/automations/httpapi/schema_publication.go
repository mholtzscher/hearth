package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"

	"github.com/danielgtaylor/huma/v2"
)

// publishDefinitionSchema keeps the canonical resource ID so its local references
// work inside OpenAPI and at Huma's standalone schema endpoint.
func publishDefinitionSchema(api huma.API, raw json.RawMessage) {
	var document map[string]any
	if err := json.Unmarshal(raw, &document); err != nil {
		panic(fmt.Errorf("automation API schema publication: %w", err))
	}
	api.OpenAPI().Components.Schemas.Map()["AutomationDefinition"] = &huma.Schema{Extensions: document}
	// Publish the Trigger branch set once so request schemas can reference it
	// without inlining a second copy. Its local $defs refs resolve against the
	// standalone schema resource.
	properties, _ := document["properties"].(map[string]any)
	triggers, _ := properties["triggers"].(map[string]any)
	triggerDocument, _ := triggers["items"].(map[string]any)
	if triggerDocument == nil {
		panic(errors.New("automation definition schema has no Trigger item schema"))
	}
	const triggerSchemaExtraMembers = 2
	trigger := make(map[string]any, len(triggerDocument)+triggerSchemaExtraMembers)
	trigger["$id"] = "urn:hearth:schema:automation-trigger:v1"
	trigger["$defs"] = document["$defs"]
	maps.Copy(trigger, triggerDocument)
	api.OpenAPI().Components.Schemas.Map()["AutomationTrigger"] = &huma.Schema{Extensions: trigger}
}
