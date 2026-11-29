package agent //nolint:testpackage // Exercises the unexported Question contract.

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/cloudwego/eino/schema"

	"github.com/mholtzscher/hearth/internal/modules/agent/sqlite/dbsqlc"
)

const validQuestionArguments = `{"question":"Which lights?","options":[` +
	`{"id":"lamps","label":"Lamps only"},{"id":"all","label":"All lights","description":"Includes the ceiling"}]}`

func TestDecodeQuestion(t *testing.T) {
	t.Parallel()
	long := func(n int) string { return strings.Repeat("a", n) }
	cases := map[string]struct {
		arguments string
		valid     bool
	}{
		"valid": {arguments: validQuestionArguments, valid: true},
		"multiple": {
			arguments: `{"question":"Rooms?","multiple":true,"options":[{"id":"a","label":"A"},{"id":"b","label":"B"}]}`,
			valid:     true,
		},
		"not json": {arguments: `{`},
		"unknown field": {
			arguments: `{"question":"Q","options":[{"id":"a","label":"A"},{"id":"b","label":"B"}],"x":1}`,
		},
		"blank question": {
			arguments: `{"question":"  ","options":[{"id":"a","label":"A"},{"id":"b","label":"B"}]}`,
		},
		"long question": {
			arguments: `{"question":"` + long(201) + `","options":[{"id":"a","label":"A"},{"id":"b","label":"B"}]}`,
		},
		"one option": {arguments: `{"question":"Q","options":[{"id":"a","label":"A"}]}`},
		"seven options": {
			arguments: `{"question":"Q","options":[{"id":"1","label":"1"},{"id":"2","label":"2"},{"id":"3","label":"3"},` +
				`{"id":"4","label":"4"},{"id":"5","label":"5"},{"id":"6","label":"6"},{"id":"7","label":"7"}]}`,
		},
		"repeated id": {arguments: `{"question":"Q","options":[{"id":"a","label":"A"},{"id":"a","label":"B"}]}`},
		"blank id":    {arguments: `{"question":"Q","options":[{"id":"","label":"A"},{"id":"b","label":"B"}]}`},
		"blank label": {arguments: `{"question":"Q","options":[{"id":"a","label":""},{"id":"b","label":"B"}]}`},
		"long label": {
			arguments: `{"question":"Q","options":[{"id":"a","label":"` + long(61) + `"},{"id":"b","label":"B"}]}`,
		},
		"long details": {
			arguments: `{"question":"Q","options":[{"id":"a","label":"A","description":"` + long(
				121,
			) + `"},{"id":"b","label":"B"}]}`,
		},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := decodeQuestion(test.arguments)
			if (err == nil) != test.valid {
				t.Fatalf("decodeQuestion error=%v, want valid=%v", err, test.valid)
			}
		})
	}
}

func TestQuestionAccepts(t *testing.T) {
	t.Parallel()
	single, err := decodeQuestion(validQuestionArguments)
	if err != nil {
		t.Fatal(err)
	}
	multiple := single
	multiple.Multiple = true
	cases := map[string]struct {
		question Question
		selected []string
		want     bool
	}{
		"single pick":           {question: single, selected: []string{"lamps"}, want: true},
		"single takes one":      {question: single, selected: []string{"lamps", "all"}},
		"none":                  {question: single},
		"unknown id":            {question: single, selected: []string{"porch"}},
		"multiple picks":        {question: multiple, selected: []string{"all", "lamps"}, want: true},
		"multiple repeated id":  {question: multiple, selected: []string{"all", "all"}},
		"multiple with unknown": {question: multiple, selected: []string{"all", "porch"}},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := test.question.accepts(test.selected); got != test.want {
				t.Fatalf("accepts(%v)=%v, want %v", test.selected, got, test.want)
			}
		})
	}
}

func TestAskUserToolResult(t *testing.T) {
	t.Parallel()
	status := &toolResultStatus{}
	ctx := context.WithValue(t.Context(), toolResultStatusKey{}, status)
	output, err := askUserTool{}.InvokableRun(ctx, validQuestionArguments)
	if err != nil || output != askUserResult || status.modeledFailure {
		t.Fatalf("valid output=%q err=%v status=%+v", output, err, status)
	}
	output, err = askUserTool{}.InvokableRun(ctx, `{"question":"Q","options":[]}`)
	if err != nil || !strings.Contains(output, "invalid ask_user arguments") || !status.modeledFailure {
		t.Fatalf("invalid output=%q err=%v status=%+v", output, err, status)
	}
}

func TestAskUserToolPublishesItsSchema(t *testing.T) {
	t.Parallel()
	info, err := askUserTool{}.Info(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	parameters, err := toolParameters(info)
	if err != nil || info.Name != askUserToolName || parameters["required"] == nil {
		t.Fatalf("info=%+v parameters=%v err=%v", info, parameters, err)
	}
}

func TestValidateMessageInputChecksAnswerShape(t *testing.T) {
	t.Parallel()
	cases := map[string]*QuestionAnswer{
		"blank call":    {CallID: " ", Selected: []string{"a"}},
		"no selection":  {CallID: "call-1"},
		"too many pick": {CallID: "call-1", Selected: []string{"1", "2", "3", "4", "5", "6", "7"}},
	}
	for name, answer := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := validateMessageInput(MessageInput{Text: "Lamps only", Answer: answer})
			if !errors.As(err, &messageTextError{}) {
				t.Fatalf("validateMessageInput error=%v", err)
			}
		})
	}
	if err := validateMessageInput(MessageInput{
		Text: "Lamps only", Answer: &QuestionAnswer{CallID: "call-1", Selected: []string{"lamps"}},
	}); err != nil {
		t.Fatalf("valid answer rejected: %v", err)
	}
}

func TestOpenQuestionRequiresAShownResult(t *testing.T) {
	t.Parallel()
	row := func(message *schema.Message) dbsqlc.ListMessagesSinceLastUserRow {
		raw, err := json.Marshal(message)
		if err != nil {
			t.Fatal(err)
		}
		return dbsqlc.ListMessagesSinceLastUserRow{Role: string(message.Role), MessageJson: string(raw)}
	}
	asked := row(
		schema.AssistantMessage(
			"",
			[]schema.ToolCall{nativeTestCall("ask-1", askUserToolName, validQuestionArguments)},
		),
	)
	result := func(content string, modeledFailure bool) dbsqlc.ListMessagesSinceLastUserRow {
		message := &schema.Message{Role: schema.Tool, ToolCallID: "ask-1", ToolName: askUserToolName, Content: content}
		if modeledFailure {
			message.Extra = map[string]any{modeledToolFailureKey: true}
		}
		return row(message)
	}
	cases := map[string]struct {
		rows []dbsqlc.ListMessagesSinceLastUserRow
		open bool
	}{
		"shown": {
			rows: []dbsqlc.ListMessagesSinceLastUserRow{asked, result(askUserResult, false)},
			open: true,
		},
		"result not saved": {rows: []dbsqlc.ListMessagesSinceLastUserRow{asked}},
		"rejected":         {rows: []dbsqlc.ListMessagesSinceLastUserRow{asked, result("error: invalid", true)}},
		"failed call":      {rows: []dbsqlc.ListMessagesSinceLastUserRow{asked, result(failedToolOutcome, false)}},
		"not asked":        {rows: []dbsqlc.ListMessagesSinceLastUserRow{result(askUserResult, false)}},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			question, open, err := openQuestion(test.rows, "ask-1")
			if err != nil || open != test.open || (open && question.Question != "Which lights?") {
				t.Fatalf("openQuestion = %+v, %v, %v; want open=%v", question, open, err, test.open)
			}
		})
	}
}
