package agent

import (
	"encoding/json"
	"fmt"

	"github.com/danielgtaylor/huma/v2"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/dashboards"
)

// Artifact is the agent's narrow projection of the product-owned formats.
type Artifact struct {
	dashboards.Artifact `json:"-"`

	Changes    *automations.ChangeArtifact `json:"-"`
	Automation *automations.Artifact       `json:"-"`
}

const firstUnsupportedAutomationArtifactVersion = 2

// Schema documents the product formats without moving their ownership.
//
//nolint:goconst // JSON Schema keywords are clearer as literals.
func (Artifact) Schema(_ huma.Registry) *huma.Schema {
	view := map[string]any{
		"type":     "object",
		"required": []string{"kind", "artifact_id", "definition"},
		"properties": map[string]any{
			"kind": map[string]any{
				"const": "hearth.view",
			},
			"artifact_id": map[string]any{"type": "string"},
			"definition":  map[string]any{"type": "object"},
		},
	}
	automation := map[string]any{
		"type":     "object",
		"required": []string{"kind", "artifact_id", "schema_version"},
		"properties": map[string]any{
			"kind": map[string]any{
				"const": "hearth.automation",
			},
			"artifact_id":    map[string]any{"type": "string"},
			"schema_version": map[string]any{"type": "integer"},
		},
		"oneOf": []any{
			artifactModeSchema("reference", []string{"automation_id"}),
			artifactModeSchema("create", []string{"definition_json"}),
			artifactModeSchema("replace", []string{"automation_id", "expected_revision", "definition_json"}),
			map[string]any{
				"properties": map[string]any{
					"schema_version": map[string]any{
						"type":    "integer",
						"minimum": firstUnsupportedAutomationArtifactVersion,
					},
				},
			},
		},
	}
	return &huma.Schema{Extensions: map[string]any{"oneOf": []any{view, automation, changeArtifactSchema()}}}
}

//nolint:goconst // JSON Schema keywords are clearer as literals.
func artifactModeSchema(mode string, fields []string) map[string]any {
	properties := map[string]any{
		"kind":           map[string]any{"const": "hearth.automation"},
		"artifact_id":    map[string]any{"type": "string"},
		"schema_version": map[string]any{"const": 1},
		"mode":           map[string]any{"const": mode},
	}
	for _, field := range fields {
		if field == "expected_revision" {
			properties[field] = map[string]any{"type": "integer", "minimum": 1}
		} else {
			properties[field] = map[string]any{"type": "string"}
		}
	}
	required := append([]string{"kind", "artifact_id", "schema_version", "mode"}, fields...)
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties":           properties,
		"required":             required,
	}
}

//nolint:goconst // JSON Schema keywords are clearer as literals.
func changeArtifactSchema() map[string]any {
	var input struct {
		Properties map[string]any `json:"properties"`
	}
	if err := json.Unmarshal(proposeChangesSchema, &input); err != nil {
		panic(err)
	}
	properties := input.Properties
	properties["kind"] = map[string]any{"const": automations.ChangeArtifactKind}
	properties["schema_version"] = map[string]any{"const": 1}
	properties["artifact_id"] = map[string]any{"type": "string"}
	properties["definition_json"] = map[string]any{"type": "string"}
	base := func(mode string) map[string]any {
		fields := map[string]any{
			"mode":              map[string]any{"const": mode},
			"definition_sha256": map[string]any{"type": "string", "pattern": "^[0-9a-f]{64}$"},
		}
		required := []string{"mode", "definition_sha256"}
		if mode == "replace" {
			fields["automation_id"] = map[string]any{"type": "string"}
			fields["expected_revision"] = map[string]any{"type": "integer", "minimum": 1}
			required = append(required, "automation_id", "expected_revision")
		}
		return map[string]any{
			"type":                 "object",
			"properties":           fields,
			"required":             required,
			"additionalProperties": false,
		}
	}
	properties["base"] = map[string]any{"oneOf": []any{base("create"), base("replace")}}
	return map[string]any{
		"type":                 "object",
		"properties":           properties,
		"additionalProperties": false,
		"required": []string{
			"kind",
			"schema_version",
			"artifact_id",
			"base",
			"summary",
			"changes",
			"definition_json",
		},
	}
}

func (artifact Artifact) MarshalJSON() ([]byte, error) {
	if artifact.Changes != nil {
		return json.Marshal(artifact.Changes)
	}
	if artifact.Automation != nil {
		return json.Marshal(artifact.Automation)
	}
	return json.Marshal(artifact.Artifact)
}

func (artifact *Artifact) UnmarshalJSON(raw []byte) error {
	var envelope struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return err
	}
	switch envelope.Kind {
	case "hearth.view":
		value, err := dashboards.ReadArtifact(raw)
		if err != nil {
			return err
		}
		*artifact = viewArtifact(value)
	case automations.ChangeArtifactKind:
		value, err := automations.ParseChangeArtifact(raw)
		if err != nil {
			return err
		}
		*artifact = Artifact{Changes: &value}
	case "hearth.automation":
		value, err := automations.ReadArtifact(raw)
		if err != nil {
			return err
		}
		*artifact = automationArtifact(value)
	default:
		return fmt.Errorf("unsupported artifact kind")
	}
	return nil
}

func viewArtifact(value dashboards.Artifact) Artifact        { return Artifact{Artifact: value} }
func automationArtifact(value automations.Artifact) Artifact { return Artifact{Automation: &value} }
