//go:build integration

package agent //nolint:testpackage // Tests construct the service without a chat model.

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cloudwego/eino/schema"

	"github.com/mholtzscher/hearth/internal/modules/agent/sqlite/dbsqlc"
	"github.com/mholtzscher/hearth/internal/platform/db/dbtest"
)

func newListFixture(t *testing.T) *listFixture {
	t.Helper()
	database := dbtest.OpenMigrated(t, filepath.Join(t.TempDir(), "hearth.db"))
	service := &Service{
		database: database,
		queries:  dbsqlc.New(database),
	}
	return &listFixture{t: t, service: service, ctx: context.Background()}
}

func TestListConversationsNewestActivityFirst(t *testing.T) {
	t.Parallel()
	fix := newListFixture(t)

	older := fix.create()
	fix.persist(older.ID, schema.UserMessage("what devices do you see?"))
	fix.persist(older.ID, schema.AssistantMessage("two devices", nil))

	quieter := fix.create()

	summaries := fix.list()
	if len(summaries) != 2 {
		t.Fatalf("ListConversations returned %d conversations, want 2", len(summaries))
	}
	// The untouched conversation was created after the first message on the
	// older one, so it sorts first until the older one gets new activity.
	if summaries[0].ID != quieter.ID {
		t.Fatalf("summaries[0] = %s, want untouched %s first", summaries[0].ID, quieter.ID)
	}
	if summaries[0].MessageCount != 0 {
		t.Fatalf("untouched message count = %d, want 0", summaries[0].MessageCount)
	}
	if summaries[0].Preview != "" {
		t.Fatalf("untouched preview = %q, want empty", summaries[0].Preview)
	}
	if summaries[0].LastMessageAt != nil {
		t.Fatalf("untouched last message = %v, want nil", summaries[0].LastMessageAt)
	}
	if summaries[1].ID != older.ID {
		t.Fatalf("summaries[1] = %s, want messaged %s second", summaries[1].ID, older.ID)
	}
	if summaries[1].MessageCount != 2 {
		t.Fatalf("messaged message count = %d, want 2", summaries[1].MessageCount)
	}
	if summaries[1].Preview != "what devices do you see?" {
		t.Fatalf("preview = %q, want first user message", summaries[1].Preview)
	}
	if summaries[1].LastMessageAt == nil {
		t.Fatal("messaged last message is nil, want newest message time")
	}

	// The preview still comes from the first user message after new activity.
	fix.persist(older.ID, schema.UserMessage("and now?"))
	summaries = fix.list()
	if summaries[0].ID != older.ID {
		t.Fatalf("after activity summaries[0] = %s, want %s", summaries[0].ID, older.ID)
	}
	if summaries[0].Preview != "what devices do you see?" {
		t.Fatalf("preview after activity = %q, want first user message", summaries[0].Preview)
	}
}

func TestListConversationsPreviewTruncates(t *testing.T) {
	t.Parallel()
	fix := newListFixture(t)

	conversation := fix.create()
	fix.persist(conversation.ID, schema.UserMessage(strings.Repeat("word ", 30)))

	summaries := fix.list()
	if len(summaries) != 1 {
		t.Fatalf("ListConversations returned %d conversations, want 1", len(summaries))
	}
	preview := summaries[0].Preview
	if got, want := len([]rune(preview)), maxPreviewRunes+1; got != want {
		t.Fatalf("preview length = %d runes, want %d (truncated plus ellipsis)", got, want)
	}
	if !strings.HasSuffix(preview, "…") {
		t.Fatalf("preview = %q, want trailing ellipsis", preview)
	}
	if !strings.HasPrefix(preview, "word word") {
		t.Fatalf("preview = %q, want leading message text", preview)
	}
}

// TestListConversationsPreviewUsesTheFirstUserMessage protects the sidebar
// preview source now that the summary query supplies it: the preview is the
// conversation's first user message, not its first row, and later user messages
// never replace it. It fails if the preview is selected without the user-role
// filter or by newest row.
func TestListConversationsPreviewUsesTheFirstUserMessage(t *testing.T) {
	t.Parallel()
	fix := newListFixture(t)

	conversation := fix.create()
	fix.persist(conversation.ID, schema.AssistantMessage("answer without a question", nil))
	fix.persist(conversation.ID, schema.UserMessage("first user question"))
	fix.persist(conversation.ID, schema.UserMessage("second user question"))

	summaries := fix.list()
	if len(summaries) != 1 {
		t.Fatalf("ListConversations returned %d conversations, want 1", len(summaries))
	}
	if summaries[0].Preview != "first user question" {
		t.Fatalf("preview = %q, want the first user message", summaries[0].Preview)
	}
	if summaries[0].MessageCount != 3 {
		t.Fatalf("message count = %d, want 3", summaries[0].MessageCount)
	}

	// A conversation without a user message keeps an empty preview.
	quiet := fix.create()
	fix.persist(quiet.ID, schema.AssistantMessage("still no question", nil))
	summaries = fix.list()
	for _, summary := range summaries {
		if summary.ID == quiet.ID && summary.Preview != "" {
			t.Fatalf("preview = %q, want empty without a user message", summary.Preview)
		}
	}
}

func TestConversationAutomationFollowsLatestUserMessage(t *testing.T) {
	t.Parallel()
	fix := newListFixture(t)
	id := fix.create().ID
	for _, draft := range []AutomationContext{
		{Mode: "create", DefinitionJSON: automationDraftDefinition},
		{Mode: "replace", AutomationID: "aut_01890f47-7a6b-7c4d-8e9f-0123456789ab", ExpectedRevision: 2, DefinitionJSON: automationDraftDefinition},
	} {
		message := schema.UserMessage("Change this")
		message.Extra = map[string]any{automationContextKey: draft}
		fix.persist(id, message)
		fix.persist(id, schema.AssistantMessage("Done", nil))
		if got := fix.list()[0].Automation; got == nil || got.AutomationID != draft.AutomationID ||
			got.Name != "Precise" {
			t.Fatalf("wrong Automation label: %+v", got)
		}
	}
	fix.persist(id, schema.UserMessage("What's the temperature?"))
	if got := fix.list()[0].Automation; got != nil {
		t.Fatalf("stale Automation label: %+v", got)
	}
}
