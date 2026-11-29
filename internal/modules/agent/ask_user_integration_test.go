//go:build integration

package agent //nolint:testpackage // Tests drive durable Question turns through real SQLite.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

// askingModel asks on its first call of each turn and answers plainly
// otherwise. calls counts real model calls.
type askingModel struct {
	scriptedTurnModel

	calls atomic.Int32
}

func newAskingModel(t *testing.T, replies func(step int32, messages []*schema.Message) *schema.Message) *askingModel {
	t.Helper()
	asking := &askingModel{}
	asking.generate = func(_ context.Context, messages []*schema.Message, _ ...model.Option) (*schema.Message, error) {
		return replies(asking.calls.Add(1), messages), nil
	}
	return asking
}

func askCall(id, arguments string) *schema.Message {
	return schema.AssistantMessage("Not shown.", []schema.ToolCall{nativeTestCall(id, askUserToolName, arguments)})
}

func TestQuestionEndsTurnWithoutAnotherModelCall(t *testing.T) {
	t.Parallel()
	script := newAskingModel(t, func(step int32, _ []*schema.Message) *schema.Message {
		if step > 1 {
			t.Errorf("model called again after a shown Question (step %d)", step)
		}
		return askCall("ask-1", validQuestionArguments)
	})
	service := newTurnService(t, script)
	conversation := mustCreateConversation(t, service)
	var events []TurnEvent
	turn, err := service.SendMessageWithEvents(
		t.Context(), conversation.ID, MessageInput{Text: "Dim the lights"},
		func(event TurnEvent) { events = append(events, event) },
	)
	if err != nil || turn.Reply != "" || !slices.Equal(turn.ToolCalls, []string{askUserToolName}) {
		t.Fatalf("turn=%+v err=%v", turn, err)
	}
	if terminal := events[len(events)-1]; terminal.Type != EventTurnFinished || terminal.Reply != "" {
		t.Fatalf("terminal event=%+v", terminal)
	}
	history, err := service.History(t.Context(), conversation.ID)
	if err != nil {
		t.Fatal(err)
	}
	// The closing message is never stored: history ends with the tool result.
	if len(history) != 3 || history[1].Calls[0].Name != askUserToolName ||
		history[2].Role != "tool" || history[2].Content != askUserResult {
		t.Fatalf("history=%+v", history)
	}
	if _, hasState := service.TurnState(conversation.ID); hasState {
		t.Fatal("finished Question turn left a turn state")
	}
}

func TestInvalidQuestionLetsModelRetry(t *testing.T) {
	t.Parallel()
	script := newAskingModel(t, func(step int32, messages []*schema.Message) *schema.Message {
		switch step {
		case 1:
			return askCall("ask-bad", `{"question":"Which?","options":[{"id":"a","label":"A"}]}`)
		case 2:
			last := messages[len(messages)-1]
			if last.Role != schema.Tool || !strings.Contains(last.Content, "invalid ask_user arguments") {
				t.Errorf("retry did not see the rejection: %+v", last)
			}
			return askCall("ask-good", validQuestionArguments)
		default:
			t.Errorf("model called again after a shown Question (step %d)", step)
			return schema.AssistantMessage("unexpected", nil)
		}
	})
	service := newTurnService(t, script)
	conversation := mustCreateConversation(t, service)
	if _, err := service.SendMessage(t.Context(), conversation.ID, MessageInput{Text: "Dim the lights"}); err != nil {
		t.Fatal(err)
	}
	if script.calls.Load() != 2 {
		t.Fatalf("model calls=%d, want 2", script.calls.Load())
	}
	// The rejected call is not a Question the person can answer.
	_, err := service.SendMessage(t.Context(), conversation.ID, MessageInput{
		Text: "A", Answer: &QuestionAnswer{CallID: "ask-bad", Selected: []string{"a"}},
	})
	if !errors.As(err, &messageTextError{}) || script.calls.Load() != 2 {
		t.Fatalf("answer to rejected call err=%v calls=%d", err, script.calls.Load())
	}
}

func TestAnswerStartsNextTurnWithQuestionInHistory(t *testing.T) {
	t.Parallel()
	script := newAskingModel(t, func(step int32, messages []*schema.Message) *schema.Message {
		if step == 1 {
			return askCall("ask-1", validQuestionArguments)
		}
		// History keeps the Question pair before the answer.
		asked := slices.IndexFunc(messages, func(message *schema.Message) bool {
			return len(message.ToolCalls) == 1 && message.ToolCalls[0].ID == "ask-1"
		})
		if asked < 0 || len(messages) != asked+3 || messages[asked+1].ToolCallID != "ask-1" ||
			messages[asked+2].Content != "Lamps only" {
			t.Errorf("answer turn input=%+v", messages)
		}
		return schema.AssistantMessage("Dimming the lamps.", nil)
	})
	service := newTurnService(t, script)
	conversation := mustCreateConversation(t, service)
	if _, err := service.SendMessage(t.Context(), conversation.ID, MessageInput{Text: "Dim the lights"}); err != nil {
		t.Fatal(err)
	}
	answer := &QuestionAnswer{CallID: "ask-1", Selected: []string{"lamps"}}
	turn, err := service.SendMessage(t.Context(), conversation.ID, MessageInput{Text: "Lamps only", Answer: answer})
	if err != nil || turn.Reply != "Dimming the lamps." {
		t.Fatalf("answer turn=%+v err=%v", turn, err)
	}
	history, err := service.History(t.Context(), conversation.ID)
	if err != nil || len(history) != 5 || history[3].Answer == nil ||
		history[3].Answer.CallID != "ask-1" || !slices.Equal(history[3].Answer.Selected, []string{"lamps"}) {
		t.Fatalf("history=%+v err=%v", history, err)
	}
	// Once answered, the Question is closed.
	_, err = service.SendMessage(t.Context(), conversation.ID, MessageInput{Text: "All lights", Answer: &QuestionAnswer{
		CallID: "ask-1", Selected: []string{"all"},
	}})
	if !errors.As(err, &messageTextError{}) || err.Error() != "this question is no longer open" {
		t.Fatalf("second answer err=%v", err)
	}
	// A stale pick, such as one from a second tab, does not mark the turn failed.
	if state, hasState := service.TurnState(conversation.ID); hasState {
		t.Fatalf("stale answer left turn state %+v", state)
	}
}

func TestQuestionOnLastIterationStillEndsTurn(t *testing.T) {
	t.Parallel()
	script := newAskingModel(t, func(int32, []*schema.Message) *schema.Message {
		return askCall("ask-1", validQuestionArguments)
	})
	service := newTurnService(t, script)
	service.maxIterations = 1
	conversation := mustCreateConversation(t, service)
	turn, err := service.SendMessage(t.Context(), conversation.ID, MessageInput{Text: "Dim the lights"})
	if err != nil || turn.Reply != "" || script.calls.Load() != 1 {
		t.Fatalf("turn=%+v err=%v calls=%d", turn, err, script.calls.Load())
	}
}

func TestAnswerRejectsPicksTheQuestionDidNotOffer(t *testing.T) {
	t.Parallel()
	script := newAskingModel(t, func(step int32, _ []*schema.Message) *schema.Message {
		if step == 1 {
			return askCall("ask-1", validQuestionArguments)
		}
		return schema.AssistantMessage("OK.", nil)
	})
	service := newTurnService(t, script)
	conversation := mustCreateConversation(t, service)
	if _, err := service.SendMessage(t.Context(), conversation.ID, MessageInput{Text: "Dim the lights"}); err != nil {
		t.Fatal(err)
	}
	for name, answer := range map[string]QuestionAnswer{
		"unknown call":  {CallID: "ask-2", Selected: []string{"lamps"}},
		"unknown id":    {CallID: "ask-1", Selected: []string{"porch"}},
		"two of single": {CallID: "ask-1", Selected: []string{"lamps", "all"}},
	} {
		_, err := service.SendMessage(t.Context(), conversation.ID, MessageInput{Text: "x", Answer: &answer})
		if !errors.As(err, &messageTextError{}) {
			t.Fatalf("%s: err=%v", name, err)
		}
	}
	if script.calls.Load() != 1 {
		t.Fatalf("rejected answers reached the model: calls=%d", script.calls.Load())
	}
	// A typed reply passes over the Question; a later pick is stale.
	if _, err := service.SendMessage(t.Context(), conversation.ID, MessageInput{Text: "Just the hallway"}); err != nil {
		t.Fatal(err)
	}
	_, err := service.SendMessage(t.Context(), conversation.ID, MessageInput{
		Text: "Lamps only", Answer: &QuestionAnswer{CallID: "ask-1", Selected: []string{"lamps"}},
	})
	if !errors.As(err, &messageTextError{}) {
		t.Fatalf("stale answer err=%v", err)
	}
}
