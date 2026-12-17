package agent

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/schema"

	"github.com/mholtzscher/hearth/internal/modules/agent/sqlite/dbsqlc"
)

// maxPreviewRunes bounds the sidebar preview taken from the first user message.
const maxPreviewRunes = 80

func conversationSummaryFromRow(row dbsqlc.ListConversationSummariesRow) (ConversationSummary, error) {
	parsed, parseErr := decodeAgentTimestamp(row.CreatedAt)
	if parseErr != nil {
		return ConversationSummary{}, fmt.Errorf("agent list conversations: %w", parseErr)
	}
	summary := ConversationSummary{
		ID:           row.ID,
		CreatedAt:    parsed,
		MessageCount: int(row.MessageCount),
	}
	if row.LastMessageAt.Valid {
		last, lastErr := decodeAgentTimestamp(row.LastMessageAt.String)
		if lastErr != nil {
			return ConversationSummary{}, fmt.Errorf("agent list conversations: %w", lastErr)
		}
		summary.LastMessageAt = &last
	}
	if row.FirstUserMessageJson.Valid {
		preview, previewErr := previewFromMessageJSON(row.FirstUserMessageJson.String)
		if previewErr != nil {
			return ConversationSummary{}, previewErr
		}
		summary.Preview = preview
	}
	if row.LastUserMessageJson.Valid {
		summary.Automation = conversationAutomation(row.LastUserMessageJson.String)
	}
	return summary, nil
}

// previewFromMessageJSON renders the sidebar preview from a persisted message
// row: its content with whitespace collapsed and bounded by maxPreviewRunes.
func previewFromMessageJSON(raw string) (string, error) {
	var message schema.Message
	if err := json.Unmarshal([]byte(raw), &message); err != nil {
		return "", fmt.Errorf("agent list conversations: %w", err)
	}
	preview := strings.Join(strings.Fields(message.Content), " ")
	if len([]rune(preview)) > maxPreviewRunes {
		preview = string([]rune(preview)[:maxPreviewRunes]) + "…"
	}
	return preview, nil
}

// ConversationAutomation names a draft as it was when the user sent it.
type ConversationAutomation struct {
	AutomationID string `json:"automation_id,omitempty"`
	Name         string `json:"name"`
}

// Read only the label: an older draft need not pass today's authoring rules.
func conversationAutomation(message string) *ConversationAutomation {
	raw := rawAutomationContext([]byte(message))
	var context struct {
		AutomationID   string `json:"automation_id"`
		DefinitionJSON string `json:"definition_json"`
	}
	if raw == nil || json.Unmarshal(raw, &context) != nil {
		return nil
	}
	var definition struct {
		Name string `json:"name"`
	}
	if json.Unmarshal([]byte(context.DefinitionJSON), &definition) != nil || definition.Name == "" {
		return nil
	}
	return &ConversationAutomation{AutomationID: context.AutomationID, Name: definition.Name}
}
