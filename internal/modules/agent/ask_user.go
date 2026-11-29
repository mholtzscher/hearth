package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	einojsonschema "github.com/eino-contrib/jsonschema"

	"github.com/mholtzscher/hearth/internal/modules/agent/sqlite/dbsqlc"
)

const askUserToolName = "ask_user"

// questionAnswerKey stores a user row's link to the Question it answers.
const questionAnswerKey = "hearth_question_answer_v1"

// questionClosingKey marks the assistant message that ends a turn after a
// Question without calling the model. It is never persisted.
const questionClosingKey = "hearth_question_closing"

const (
	maxQuestionRunes    = 200
	minQuestionOptions  = 2
	maxQuestionOptions  = 6
	maxOptionIDRunes    = 40
	maxOptionLabelRunes = 60
	maxOptionDescRunes  = 120
)

// askUserResult is what the model reads after asking. The turn ends before the
// model runs again, so the next model call sees it next to the answer.
const askUserResult = "Question shown. End your reply; the person's answer arrives as their next message."

const askUserDescription = "Ask the person one question with 2-6 short answers they pick from, then stop. " +
	"Ask only when the answer changes what you do and no tool can find it out. " +
	"Put everything they need to decide in question; text you write alongside this call is not shown. " +
	"Ask before acting: do not call Command tools in the same batch. " +
	"Your turn ends after this call, and their answer arrives as their next message."

const askUserParameters = `{
  "type": "object",
  "additionalProperties": false,
  "required": ["question", "options"],
  "properties": {
    "question": {"type": "string", "minLength": 1, "maxLength": 200, "description": "The whole question, in plain words."},
    "options": {
      "type": "array", "minItems": 2, "maxItems": 6,
      "description": "Answers to pick from. Ids are unique.",
      "items": {
        "type": "object",
        "additionalProperties": false,
        "required": ["id", "label"],
        "properties": {
          "id": {"type": "string", "minLength": 1, "maxLength": 40},
          "label": {"type": "string", "minLength": 1, "maxLength": 60},
          "description": {"type": "string", "maxLength": 120}
        }
      }
    },
    "multiple": {"type": "boolean", "description": "True lets the person pick more than one answer."}
  }
}`

// Question is the arguments of one ask_user call.
type Question struct {
	Question string           `json:"question"`
	Options  []QuestionOption `json:"options"`
	Multiple bool             `json:"multiple,omitempty"`
}

// QuestionOption is one answer a person can pick.
type QuestionOption struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// QuestionAnswer links a user message to the ask_user call it answers.
type QuestionAnswer struct {
	CallID   string   `json:"call_id"  minLength:"1" maxLength:"200" doc:"The ask_user call this message answers"`
	Selected []string `json:"selected"                               doc:"Picked option ids"                      minItems:"1" maxItems:"6"`
}

// decodeQuestion reads and checks ask_user arguments, whether from the model
// or from a stored call.
func decodeQuestion(arguments string) (Question, error) {
	var question Question
	decoder := json.NewDecoder(strings.NewReader(arguments))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&question); err != nil {
		return Question{}, errors.New("arguments must be a JSON object with question, options, and optional multiple")
	}
	if err := question.validate(); err != nil {
		return Question{}, err
	}
	return question, nil
}

func (question Question) validate() error {
	if strings.TrimSpace(question.Question) == "" || utf8.RuneCountInString(question.Question) > maxQuestionRunes {
		return fmt.Errorf("question must be 1-%d characters", maxQuestionRunes)
	}
	if len(question.Options) < minQuestionOptions || len(question.Options) > maxQuestionOptions {
		return fmt.Errorf("options must list %d-%d answers", minQuestionOptions, maxQuestionOptions)
	}
	seen := make(map[string]bool, len(question.Options))
	for _, option := range question.Options {
		switch {
		case strings.TrimSpace(option.ID) == "" || utf8.RuneCountInString(option.ID) > maxOptionIDRunes:
			return fmt.Errorf("each option id must be 1-%d characters", maxOptionIDRunes)
		case seen[option.ID]:
			return fmt.Errorf("option id %q is repeated", option.ID)
		case strings.TrimSpace(option.Label) == "" || utf8.RuneCountInString(option.Label) > maxOptionLabelRunes:
			return fmt.Errorf("each option label must be 1-%d characters", maxOptionLabelRunes)
		case utf8.RuneCountInString(option.Description) > maxOptionDescRunes:
			return fmt.Errorf("each option description must be at most %d characters", maxOptionDescRunes)
		}
		seen[option.ID] = true
	}
	return nil
}

// accepts reports whether selected is a valid pick for this Question.
func (question Question) accepts(selected []string) bool {
	if len(selected) == 0 || (!question.Multiple && len(selected) != 1) {
		return false
	}
	for index, id := range selected {
		if slices.Contains(selected[:index], id) ||
			!slices.ContainsFunc(question.Options, func(option QuestionOption) bool { return option.ID == id }) {
			return false
		}
	}
	return true
}

func (answer *QuestionAnswer) validate() error {
	if strings.TrimSpace(answer.CallID) == "" || len(answer.Selected) == 0 ||
		len(answer.Selected) > maxQuestionOptions {
		return messageTextError{detail: "invalid question answer"}
	}
	return nil
}

// askUserTool shows a Question. A valid call makes the turn end without
// another model call; see turnModel.Generate.
type askUserTool struct{}

func (askUserTool) Info(context.Context) (*schema.ToolInfo, error) {
	var parameters einojsonschema.Schema
	if err := json.Unmarshal([]byte(askUserParameters), &parameters); err != nil {
		return nil, fmt.Errorf("ask_user schema: %w", err)
	}
	return &schema.ToolInfo{
		Name:        askUserToolName,
		Desc:        askUserDescription,
		ParamsOneOf: schema.NewParamsOneOfByJSONSchema(&parameters),
	}, nil
}

func (askUserTool) InvokableRun(ctx context.Context, arguments string, _ ...tool.Option) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", toolCallError{err: err}
	}
	if _, err := decodeQuestion(arguments); err != nil {
		if status, ok := ctx.Value(toolResultStatusKey{}).(*toolResultStatus); ok {
			status.modeledFailure = true
		}
		return "error: invalid ask_user arguments: " + err.Error() + ". Fix them and call ask_user again.", nil
	}
	return askUserResult, nil
}

// questionClosing is the assistant message that ends a turn after a Question.
func questionClosing() *schema.Message {
	return &schema.Message{Role: schema.Assistant, Extra: map[string]any{questionClosingKey: true}}
}

func isQuestionClosing(message *schema.Message) bool {
	return message != nil && message.Extra[questionClosingKey] == true
}

// checkQuestionAnswer accepts an answer only to a Question the latest reply
// asked. It runs while the turn holds the conversation, so no other turn can
// answer or pass over the Question between this check and the user row.
func (service *Service) checkQuestionAnswer(ctx context.Context, conversationID string, answer *QuestionAnswer) error {
	if answer == nil {
		return nil
	}
	rows, err := service.queries.ListMessagesSinceLastUser(ctx, dbsqlc.ListMessagesSinceLastUserParams{
		ConversationID: conversationID,
	})
	if err != nil {
		return fmt.Errorf("agent question answer: %w", err)
	}
	question, open, err := openQuestion(rows, answer.CallID)
	if err != nil {
		return err
	}
	if !open {
		return messageTextError{detail: "this question is no longer open"}
	}
	if !question.accepts(answer.Selected) {
		return messageTextError{detail: "invalid question answer"}
	}
	return nil
}

// openQuestion finds the Question callID asked in the latest reply's rows: an
// ask_user call whose result shows Core accepted it. It reports false when the
// reply did not ask it, Core rejected it, or its result was never saved.
func openQuestion(rows []dbsqlc.ListMessagesSinceLastUserRow, callID string) (Question, bool, error) {
	var question *Question
	shown := false
	for _, row := range rows {
		var message schema.Message
		if err := json.Unmarshal([]byte(row.MessageJson), &message); err != nil {
			return Question{}, false, fmt.Errorf("agent question answer: %w", err)
		}
		if message.Role == schema.Tool && message.ToolCallID == callID {
			shown = message.Content == askUserResult && message.Extra[modeledToolFailureKey] != true
			continue
		}
		for _, call := range message.ToolCalls {
			if call.ID != callID || call.Function.Name != askUserToolName {
				continue
			}
			if decoded, decodeErr := decodeQuestion(call.Function.Arguments); decodeErr == nil {
				question = &decoded
			}
		}
	}
	if !shown || question == nil {
		return Question{}, false, nil
	}
	return *question, true, nil
}

// storedQuestionAnswer reads a user row's answer link; nil when it has none.
func storedQuestionAnswer(messageJSON []byte) *QuestionAnswer {
	var envelope struct {
		Extra struct {
			Answer *QuestionAnswer `json:"hearth_question_answer_v1"`
		} `json:"extra"`
	}
	if json.Unmarshal(messageJSON, &envelope) != nil {
		return nil
	}
	return envelope.Extra.Answer
}
