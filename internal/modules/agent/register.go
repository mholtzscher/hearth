package agent

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
)

// Operations is the narrow agent surface the HTTP and SSE transports call.
// Registration accepts it instead of *Service so application tests can stub it.
type Operations interface {
	CreateConversation(ctx context.Context) (Conversation, error)
	ListConversations(ctx context.Context) ([]ConversationSummary, error)
	SendMessage(ctx context.Context, conversationID string, input MessageInput) (Turn, error)
	SendMessageWithEvents(
		ctx context.Context,
		conversationID string, input MessageInput,
		emit func(TurnEvent),
	) (Turn, error)
	History(ctx context.Context, conversationID string) ([]StoredMessage, error)
	ConversationExists(ctx context.Context, conversationID string) (bool, error)
	AdmissionOpen() bool
	StarterQuestions() StarterQuestions
	RefreshStarterQuestions(ctx context.Context) error
	TurnState(conversationID string) (TurnState, bool)
}

// RegisterHTTP mounts the agent operations on api. A nil service registers
// nothing, which keeps transport fixtures lightweight. A nil logger discards
// HTTP diagnostics without affecting the service's turn diagnostics.
func RegisterHTTP(api huma.API, service Operations, logger *slog.Logger) {
	if service == nil {
		return
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	handler := &Handler{service: service, logger: logger}
	huma.Register(api, huma.Operation{
		OperationID: "create-agent-conversation", Method: http.MethodPost, Path: "/agent/conversations",
		Summary: "Open one durable agent conversation", Tags: []string{agentTag},
		Errors: []int{http.StatusInternalServerError},
	}, handler.CreateConversation)
	huma.Register(api, huma.Operation{
		OperationID: "list-agent-conversations", Method: http.MethodGet, Path: "/agent/conversations",
		Summary: "List agent conversations newest-activity-first", Tags: []string{agentTag},
		Errors: []int{http.StatusInternalServerError},
	}, handler.ListConversations)
	huma.Register(api, huma.Operation{
		OperationID: "send-agent-message", Method: http.MethodPost, Path: "/agent/conversations/{id}/messages",
		MaxBodyBytes: maxStreamBodyBytes,
		Summary:      "Send one message and run one agent turn", Tags: []string{agentTag},
		Errors: []int{
			http.StatusBadRequest, http.StatusNotFound, http.StatusServiceUnavailable,
			http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType,
			http.StatusBadGateway, http.StatusGatewayTimeout, http.StatusInternalServerError,
		},
	}, handler.SendMessage)
	huma.Register(api, huma.Operation{
		OperationID: "list-agent-messages", Method: http.MethodGet, Path: "/agent/conversations/{id}/messages",
		Summary: "Read one agent conversation oldest-first", Tags: []string{agentTag},
		Errors: []int{http.StatusNotFound, http.StatusInternalServerError},
	}, handler.History)
	registerListStarterQuestions(api, handler)
	registerRefreshStarterQuestions(api, handler)
}

const agentTag = "Agent"

// Handler is the Huma transport over the agent service.
type Handler struct {
	service Operations
	logger  *slog.Logger
}

// CreateConversationInput opens a conversation; no body is needed.
type CreateConversationInput struct{}

// CreateConversationOutput carries the new conversation identity.
type CreateConversationOutput struct {
	Body ConversationBody
}

// ConversationBody is the durable conversation identity.
type ConversationBody struct {
	ID        string `json:"id"         doc:"Canonical agent conversation ID"`
	CreatedAt string `json:"created_at" doc:"Creation time (RFC3339)"`
}

// CreateConversation opens one durable agent conversation.
func (handler *Handler) CreateConversation(
	ctx context.Context,
	_ *CreateConversationInput,
) (*CreateConversationOutput, error) {
	conversation, err := handler.service.CreateConversation(ctx)
	if err != nil {
		logHTTPFailure(ctx, handler.logger, "create-agent-conversation", "service", err)
		return nil, internalError()
	}
	return &CreateConversationOutput{Body: ConversationBody{
		ID: conversation.ID, CreatedAt: conversation.CreatedAt.Format(rfc3339Nano),
	}}, nil
}

// ListConversationsInput has no parameters; one response carries the sidebar.
type ListConversationsInput struct{}

// ListConversationsOutput carries the conversation list newest-first.
type ListConversationsOutput struct {
	Body ListConversationsBody
}

// ListConversationsBody is the sidebar payload.
type ListConversationsBody struct {
	Conversations []ConversationSummaryBody `json:"conversations" doc:"Conversations, newest activity first"`
}

// ConversationSummaryBody is one conversation with sidebar display fields.
type ConversationSummaryBody struct {
	Automation    *ConversationAutomation `json:"automation,omitempty"      doc:"Automation attached to the latest user message"`
	ID            string                  `json:"id"                        doc:"Canonical agent conversation ID"`
	CreatedAt     string                  `json:"created_at"                doc:"Creation time, RFC3339"`
	MessageCount  int                     `json:"message_count"             doc:"Persisted message rows"`
	LastMessageAt *string                 `json:"last_message_at,omitempty" doc:"Newest message time, RFC3339"`
	Preview       string                  `json:"preview"                   doc:"First user message, truncated for the sidebar"`
}

// ListConversations reads every conversation newest-activity-first.
func (handler *Handler) ListConversations(
	ctx context.Context,
	_ *ListConversationsInput,
) (*ListConversationsOutput, error) {
	summaries, err := handler.service.ListConversations(ctx)
	if err != nil {
		logHTTPFailure(ctx, handler.logger, "list-agent-conversations", "service", err)
		return nil, internalError()
	}
	body := ListConversationsBody{Conversations: make([]ConversationSummaryBody, len(summaries))}
	for index, summary := range summaries {
		entry := ConversationSummaryBody{
			ID: summary.ID, CreatedAt: summary.CreatedAt.Format(rfc3339Nano),
			MessageCount: summary.MessageCount, Preview: summary.Preview, Automation: summary.Automation,
		}
		if summary.LastMessageAt != nil {
			formatted := summary.LastMessageAt.Format(rfc3339Nano)
			entry.LastMessageAt = &formatted
		}
		body.Conversations[index] = entry
	}
	return &ListConversationsOutput{Body: body}, nil
}

// SendMessageInput carries one user message for a conversation.
type SendMessageInput struct {
	ID   string `path:"id" doc:"Canonical agent conversation ID"`
	Body SendMessageBody
}

// SendMessageBody is the user text for one turn. Its minLength/maxLength tags
// restate the bounds validateMessageText enforces, so the schema-backed route
// and the schema-less SSE route reject the same input.
type SendMessageBody = MessageInput

// SendMessageOutput carries the assistant reply and the tool trace.
type SendMessageOutput struct {
	Body TurnBody
}

// TurnBody is one completed turn: reply text plus tool names in call order.
type TurnBody struct {
	Reply     string     `json:"reply"               doc:"Assistant reply text"`
	ToolCalls []string   `json:"tool_calls"          doc:"Tool names called this turn, in order"`
	Artifacts []Artifact `json:"artifacts,omitempty"`
}

// SendMessage appends one user message and blocks until the turn completes,
// mirroring execute-entity-command: the reply is terminal when returned.
func (handler *Handler) SendMessage(
	ctx context.Context,
	input *SendMessageInput,
) (*SendMessageOutput, error) {
	if err := validateMessageInput(input.Body); err != nil {
		return nil, huma.NewError(http.StatusBadRequest, err.Error())
	}
	turn, err := handler.service.SendMessage(ctx, input.ID, input.Body)
	var invalidText messageTextError
	switch {
	case errors.Is(err, ErrConversationNotFound):
		return nil, huma.NewError(http.StatusNotFound, "agent conversation not found")
	case errors.Is(err, ErrAdmissionUnavailable):
		return nil, huma.NewError(http.StatusServiceUnavailable, "agent admission is unavailable")
	case errors.As(err, &turnCancellationError{}):
		return nil, huma.NewError(http.StatusServiceUnavailable, "agent turn canceled")
	case errors.As(err, &TurnContinuesError{}):
		return nil, huma.NewError(http.StatusServiceUnavailable, "agent turn continues in the background")
	case errors.As(err, &turnDeadlineError{}):
		return nil, huma.NewError(http.StatusGatewayTimeout, "agent turn timed out")
	case errors.As(err, &invalidText):
		return nil, huma.NewError(http.StatusBadRequest, invalidText.detail)
	case errors.As(err, &modelError{}):
		return nil, huma.NewError(http.StatusBadGateway, "agent model call failed")
	case err != nil:
		return nil, internalError()
	}
	return &SendMessageOutput{Body: TurnBody(turn)}, nil
}

// HistoryInput reads one conversation.
type HistoryInput struct {
	ID string `path:"id" doc:"Canonical agent conversation ID"`
}

// HistoryOutput carries the conversation oldest-first.
type HistoryOutput struct {
	Body HistoryBody
}

// HistoryBody is the persisted message stream and the latest turn's state.
type HistoryBody struct {
	Messages []MessageBody  `json:"messages"       doc:"Persisted messages, oldest first"`
	Turn     *TurnStateBody `json:"turn,omitempty" doc:"Latest turn while it runs or after it failed; absent once it finished or after a Core restart"`
}

// TurnStateBody is a conversation's latest turn state.
type TurnStateBody struct {
	State     string `json:"state"            enum:"running,failed" doc:"running until the turn ends; failed if it ended without a reply"`
	StartedAt string `json:"started_at"                             doc:"When the turn began running (RFC3339)"`
	Error     string `json:"error,omitempty"                        doc:"Public failure text for a failed turn"`
	Prompt    string `json:"prompt,omitempty"                       doc:"The failed turn's own message, which it may have failed before saving"`
}

// MessageBody is one persisted message with its tool-call trace.
type MessageBody struct {
	ID                int64           `json:"message_id"                   doc:"Persistence order key"`
	Role              string          `json:"role"                         doc:"Eino message role"`
	Content           string          `json:"content"                      doc:"Message text"`
	ToolCalls         []string        `json:"tool_calls"                   doc:"Tool names on an assistant message"`
	Calls             []ToolCall      `json:"calls,omitempty"`
	ToolCallID        string          `json:"tool_call_id,omitempty"`
	ToolName          string          `json:"tool_name,omitempty"`
	Artifacts         []Artifact      `json:"artifacts,omitempty"`
	ViewContext       json.RawMessage `json:"view_context,omitempty"`
	AutomationContext json.RawMessage `json:"automation_context,omitempty"`
	Answer            *QuestionAnswer `json:"answer,omitempty"             doc:"The Question a user message answers"`
	CreatedAt         string          `json:"created_at"                   doc:"Persistence time, RFC3339"`
}

// History reads one conversation back oldest-first.
func (handler *Handler) History(
	ctx context.Context,
	input *HistoryInput,
) (*HistoryOutput, error) {
	// Read the turn state before the messages. A turn saves its reply before it
	// leaves the running state, so a running state may come with the finished
	// reply, but a finished state never comes with history that lacks it.
	state, hasState := handler.service.TurnState(input.ID)
	history, err := handler.service.History(ctx, input.ID)
	switch {
	case errors.Is(err, ErrConversationNotFound):
		return nil, huma.NewError(http.StatusNotFound, "agent conversation not found")
	case err != nil:
		logHTTPFailure(ctx, handler.logger, "list-agent-messages", "service", err)
		return nil, internalError()
	}
	body := HistoryBody{Messages: make([]MessageBody, len(history))}
	if hasState {
		body.Turn = &TurnStateBody{
			State: state.State, StartedAt: state.StartedAt.Format(rfc3339Nano), Error: state.Error,
			Prompt: state.Prompt,
		}
	}
	for index, stored := range history {
		body.Messages[index] = MessageBody{
			ID: stored.ID, Role: stored.Role, Content: stored.Content,
			ToolCalls: stored.ToolCalls, CreatedAt: stored.CreatedAt.Format(rfc3339Nano),
			Calls: stored.Calls, ToolCallID: stored.ToolCallID, ToolName: stored.ToolName,
			Artifacts: stored.Artifacts, ViewContext: stored.ViewContext, AutomationContext: stored.AutomationContext,
			Answer: stored.Answer,
		}
	}
	return &HistoryOutput{Body: body}, nil
}

// internalError is the generic 500 problem: the cause never crosses the
// boundary.
func internalError() error {
	return huma.NewError(http.StatusInternalServerError, "internal error")
}
