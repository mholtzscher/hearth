package agent //nolint:testpackage // Exercises per-turn registration and stored tool rows.

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"

	"github.com/mholtzscher/hearth/internal/modules/agent/sqlite/dbsqlc"
	"github.com/mholtzscher/hearth/internal/modules/automations"
)

func TestProposeAutomationChanges(t *testing.T) {
	t.Parallel()
	const diagnostics = `{"code":"invalid_automation","diagnostics":[{"path":"/steps"}]}`
	present := &mcpBridgeTool{
		info: &schema.ToolInfo{Name: "present_automation"},
		invoke: func(ctx context.Context, input string) (string, error) {
			var request struct {
				Definition json.RawMessage `json:"definition"`
				Mode       string          `json:"mode"`
			}
			if json.Unmarshal([]byte(input), &request) != nil || request.Mode != "create" {
				t.Fatalf("presentation: %s", input)
			}
			if _, err := automations.DecodeDefinition(request.Definition); err != nil {
				return rejectChanges(ctx, diagnostics)
			}
			raw, err := json.Marshal(
				automations.Artifact{
					ArtifactID:   "aart_01890f47-7a6b-7c4d-8e9f-0123456789ab",
					Presentation: automations.PresentCreate{DefinitionJSON: string(request.Definition)},
				},
			)
			return string(raw), err
		},
	}
	tools := []tool.BaseTool{present}
	if len(automationTurnTools(tools, nil)) != 1 {
		t.Fatal("offered changes without a draft")
	}
	draft := AutomationContext{Mode: "create", DefinitionJSON: " " + automationDraftDefinition}
	bound := automationTurnTools(tools, &draft)
	proposal, ok := bound[1].(tool.InvokableTool)
	if !ok {
		t.Fatal("missing draft tool")
	}
	if info, err := proposal.Info(t.Context()); err != nil || info.Name != proposeChangesName {
		t.Fatalf("info: %v %v", info, err)
	}
	output, err := proposal.InvokableRun(
		t.Context(),
		`{"summary":"Wait longer","changes":[{"op":"set","target":"step:wait","pointer":"/duration_ms","value":5000}]}`,
	)
	if err != nil {
		t.Fatal(err)
	}
	got := storedChangeProposal(t, output)
	if got.Summary != "Wait longer" ||
		got.Base.DefinitionSHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(draft.DefinitionJSON))) ||
		!strings.Contains(got.DefinitionJSON, "9007199254740993") ||
		!strings.Contains(got.DefinitionJSON, `"duration_ms":5000`) {
		t.Fatalf("proposal: %+v", got)
	}

	output, err = proposal.InvokableRun(
		t.Context(),
		`{"summary":"Remove the wait","changes":[{"op":"remove","target":"step:wait"}]}`,
	)
	if err != nil || output != diagnostics {
		t.Fatalf("validation: %s %v", output, err)
	}
	output, err = proposal.InvokableRun(
		t.Context(),
		`{"summary":"Rename the automation","changes":[{"op":"set","target":"automation","pointer":"/name","value":"Five seconds"}]}`,
	)
	if err != nil {
		t.Fatal(err)
	}
	next := storedChangeProposal(t, output)
	if next.Base.DefinitionSHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(got.DefinitionJSON))) ||
		!strings.Contains(next.DefinitionJSON, `"duration_ms":5000`) ||
		!strings.Contains(next.DefinitionJSON, `"name":"Five seconds"`) {
		t.Fatalf("chained proposal: %+v", next)
	}
}

func storedChangeProposal(t *testing.T, output string) *automations.ChangeArtifact {
	t.Helper()
	message, err := json.Marshal(schema.Message{Role: schema.Tool, ToolName: proposeChangesName, Content: output})
	if err != nil {
		t.Fatal(err)
	}
	row, err := storedMessageFromRow(
		dbsqlc.ListMessagesRow{MessageJson: string(message), CreatedAt: "2026-01-01T00:00:00Z"},
	)
	if err != nil || len(row.Artifacts) != 1 || row.Artifacts[0].Changes == nil {
		t.Fatalf("history: %v %s", err, output)
	}
	return row.Artifacts[0].Changes
}

func TestConcurrentProposalsChainDrafts(t *testing.T) {
	t.Parallel()
	draft := AutomationContext{Mode: "create", DefinitionJSON: automationDraftDefinition}
	proposal := &proposeChangesTool{draft: draft, present: &mcpBridgeTool{
		invoke: func(_ context.Context, input string) (string, error) {
			var request struct {
				Definition json.RawMessage `json:"definition"`
			}
			if err := json.Unmarshal([]byte(input), &request); err != nil {
				return "", err
			}
			raw, err := json.Marshal(automations.Artifact{
				ArtifactID:   "aart_01890f47-7a6b-7c4d-8e9f-0123456789ab",
				Presentation: automations.PresentCreate{DefinitionJSON: string(request.Definition)},
			})
			return string(raw), err
		},
	}}
	start := make(chan struct{})
	outputs := make(chan string, 2)
	for _, args := range []string{
		`{"summary":"Wait longer","changes":[{"op":"set","target":"step:wait","pointer":"/duration_ms","value":5000}]}`,
		`{"summary":"Rename","changes":[{"op":"set","target":"automation","pointer":"/name","value":"Updated"}]}`,
	} {
		go func() {
			<-start
			output, err := proposal.InvokableRun(t.Context(), args)
			if err != nil {
				t.Error(err)
			}
			outputs <- output
		}()
	}
	close(start)
	a, b := <-outputs, <-outputs
	first, second := storedChangeProposal(t, a), storedChangeProposal(t, b)
	base := fmt.Sprintf("%x", sha256.Sum256([]byte(draft.DefinitionJSON)))
	if second.Base.DefinitionSHA256 == base {
		first, second = second, first
	}
	if first.Base.DefinitionSHA256 != base ||
		second.Base.DefinitionSHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(first.DefinitionJSON))) ||
		!strings.Contains(second.DefinitionJSON, `"duration_ms":5000`) ||
		!strings.Contains(second.DefinitionJSON, `"name":"Updated"`) {
		t.Fatalf("proposals did not chain: %+v then %+v", first, second)
	}
}
