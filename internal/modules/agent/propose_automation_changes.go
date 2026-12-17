package agent

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	einojsonschema "github.com/eino-contrib/jsonschema"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

const presentAutomationName = "present_automation"
const proposeChangesName = "propose_automation_changes"

//go:embed propose_automation_changes.schema.json
var proposeChangesSchema []byte

type proposeChangesTool struct {
	mu      sync.Mutex
	draft   AutomationContext
	present *mcpBridgeTool
}

// Bind the selected draft only for this turn. Reuse the read-only MCP
// presentation path for current references, diagnostics and artifact IDs.
func automationTurnTools(tools []tool.BaseTool, draft *AutomationContext) []tool.BaseTool {
	if draft != nil {
		for _, candidate := range tools {
			if bridge, ok := candidate.(*mcpBridgeTool); ok && bridge.info.Name == presentAutomationName {
				return append(tools, &proposeChangesTool{draft: *draft, present: bridge})
			}
		}
	}
	return tools
}

func (t *proposeChangesTool) Info(context.Context) (*schema.ToolInfo, error) {
	var params einojsonschema.Schema
	if err := json.Unmarshal(proposeChangesSchema, &params); err != nil {
		return nil, err
	}
	return &schema.ToolInfo{
		Name:        proposeChangesName,
		Desc:        "Add small edits to this turn's selected Automation draft. Give a short summary for the person and ordered changes targeting stable IDs. Each successful proposal becomes the draft for the next call this turn. On success, tell the person the change was added to their draft and to save when it looks right. Failed calls leave it unchanged. Never saves or runs it.",
		ParamsOneOf: schema.NewParamsOneOfByJSONSchema(&params),
	}, nil
}

func (t *proposeChangesTool) InvokableRun(ctx context.Context, arguments string, _ ...tool.Option) (string, error) {
	var fields map[string]json.RawMessage
	var summary string
	var changes automations.Changes
	if json.Unmarshal([]byte(arguments), &fields) != nil || len(fields) != 2 ||
		json.Unmarshal(fields["summary"], &summary) != nil ||
		!automations.ValidChangeSummary(summary) ||
		json.Unmarshal(fields["changes"], &changes) != nil {
		return rejectChanges(ctx, "Expected a summary of 1–240 characters and a changes array.")
	}
	// Presentation must succeed before another proposal can use this draft.
	t.mu.Lock()
	defer t.mu.Unlock()

	draft := []byte(t.draft.DefinitionJSON)
	result, err := automations.ApplyChanges(draft, changes)
	if err != nil {
		return rejectChanges(ctx, err.Error())
	}
	input := struct {
		Mode             string          `json:"mode"`
		AutomationID     string          `json:"automation_id,omitempty"`
		ExpectedRevision int64           `json:"expected_revision,omitempty"`
		Definition       json.RawMessage `json:"definition"`
	}{t.draft.Mode, t.draft.AutomationID, t.draft.ExpectedRevision, result}
	raw, err := json.Marshal(input)
	if err != nil {
		return "", toolCallError{err: err}
	}
	status := &toolResultStatus{}
	output, err := t.present.InvokableRun(context.WithValue(ctx, toolResultStatusKey{}, status), string(raw))
	if err != nil {
		return "", err
	}
	if status.modeledFailure {
		return rejectChanges(ctx, output)
	}
	presented, err := automations.ParseArtifact([]byte(output))
	if err != nil {
		return "", toolCallError{err: err}
	}
	artifact := automations.ChangeArtifact{
		Kind:          automations.ChangeArtifactKind,
		ArtifactID:    presented.ArtifactID,
		SchemaVersion: 1,
		Base: automations.ChangeBase{
			Mode:             t.draft.Mode,
			AutomationID:     t.draft.AutomationID,
			ExpectedRevision: t.draft.ExpectedRevision,
			DefinitionSHA256: fmt.Sprintf("%x", sha256.Sum256(draft)),
		},
		Summary:        summary,
		Changes:        changes,
		DefinitionJSON: string(result),
	}
	encoded, err := json.Marshal(artifact)
	if err != nil {
		return "", toolCallError{err: err}
	}
	if len(encoded) > 1<<20 {
		return rejectChanges(ctx, "Automation change proposal exceeds 1 MiB. Propose fewer changes.")
	}
	t.draft.DefinitionJSON = artifact.DefinitionJSON
	return string(encoded), nil
}

func rejectChanges(ctx context.Context, message string) (string, error) {
	if status, ok := ctx.Value(toolResultStatusKey{}).(*toolResultStatus); ok {
		status.modeledFailure = true
	}
	return message, nil
}
