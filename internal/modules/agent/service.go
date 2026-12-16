package agent

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	"github.com/google/uuid"
	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/packages/ssestream"

	"github.com/mholtzscher/hearth/internal/modules/agent/sqlite/dbsqlc"
	"github.com/mholtzscher/hearth/internal/platform/requestdiag"
	"github.com/mholtzscher/hearth/internal/process/lifecycle"
)

// conversationIDPrefix follows the house dev_/ent_/cmd_ ID style.
const conversationIDPrefix = "aconv_"

// rfc3339Nano matches the TEXT timestamp convention of the other tables.
const rfc3339Nano = time.RFC3339Nano

// defaultMaxIterations bounds the model-generation cycles in one turn.
const defaultMaxIterations = 10

// defaultSystemPrompt gives every conversation the same household-assistant
// behavior. Card-specific dashboard guidance lives in the compose_view
// contract, and Automation authoring guidance in the hearth-automations skill,
// so each loads only when the model selects it.
//
//go:embed system_prompt.md
var defaultSystemPrompt string

// Turn event types streamed while a turn runs; clients render tool activity
// incrementally and reconcile with history on turn.finished.
const (
	// EventTurnStarted opens one streamed turn.
	EventTurnStarted = "turn.started"
	// EventToolPreparing announces a tool call the model has begun writing,
	// before its arguments are complete. tool.started follows only if the
	// model's response completes and the call runs.
	EventToolPreparing = "tool.preparing"
	// EventToolStarted announces one tool execution with its arguments.
	EventToolStarted = "tool.started"
	// EventToolFinished delivers one tool result (truncated for the stream;
	// the full row stays in history).
	EventToolFinished = "tool.finished"
	// EventViewPresented delivers a committed view artifact.
	EventViewPresented = "view.presented"
	// EventAutomationPresented delivers a committed Automation artifact.
	EventAutomationPresented = "automation.presented"
	// EventTurnFinished closes the turn with the reply text.
	EventTurnFinished = "turn.finished"
	// EventTurnFailed closes the turn with a generic failure; the cause
	// stays server-side like every other boundary.
	EventTurnFailed = "turn.failed"
)

// maxEventResult bounds tool result bytes per stream event.
const maxEventResult = 4000

// maxMessageRunes bounds one user message. The blocking transport repeats the
// same 4000 in its Huma maxLength tag, which cannot reference a constant.
const maxMessageRunes = 4000

// historyRowBudget bounds how many persisted rows one turn rebuilds from a
// conversation. Each model response occupies one row, including a parallel
// tool-call batch; each completed tool result occupies its own row.
const historyRowBudget = 200

// historyByteBudget bounds encoded prepared messages, including the current
// user message. Bytes, not tokens, keep the bound provider-independent. Only
// whole recent turns inside it are kept, so an active conversation cannot grow
// until the provider rejects every later turn.
const historyByteBudget = 256 * 1024

// TurnEvent is one streamed turn update.
type TurnEvent struct {
	Type      string    `json:"type"`
	CallID    string    `json:"call_id,omitempty"`
	Artifact  *Artifact `json:"artifact,omitempty"`
	Name      string    `json:"name,omitempty"`
	Arguments string    `json:"arguments,omitempty"`
	Result    string    `json:"result,omitempty"`
	Reply     string    `json:"reply,omitempty"`
	ToolCalls []string  `json:"tool_calls,omitempty"`
	Error     string    `json:"error,omitempty"`
}

// truncateEventResult keeps stream frames small; history keeps full rows.
func truncateEventResult(result string) string {
	if len(result) <= maxEventResult {
		return result
	}
	return result[:maxEventResult] + "…[truncated]"
}

// ErrConversationNotFound is returned when a turn or read names an unknown
// conversation.
var ErrConversationNotFound = errors.New("agent conversation not found")

// messageTextError marks invalid message input or a model-input budget failure.
// Its fixed client-facing detail does not echo rejected values. Budget failures
// can occur after the user message has been persisted.
type messageTextError struct{ detail string }

func (invalid messageTextError) Error() string { return invalid.detail }

// validateMessageText rejects the user text neither transport accepts as a
// message. The blocking route's Huma schema declares the same empty and length
// bounds; this check backs it up and is the only bound the schema-less SSE
// route has.
func validateMessageText(text string) error {
	trimmed := strings.TrimSpace(text)
	switch {
	case trimmed == "":
		return messageTextError{detail: "agent message text is required"}
	case len([]rune(trimmed)) > maxMessageRunes:
		return messageTextError{
			detail: fmt.Sprintf("agent message text must be at most %d characters", maxMessageRunes),
		}
	}
	return nil
}

// Config assembles the agent service. The model is shared, while each turn
// constructs an ADK runner. ChatModel replaces the constructed provider model for
// tests and embedding; when it is set, Model credentials are not required. A
// nil Logger selects [slog.Default].
type Config struct {
	DB            *sql.DB
	Tools         []tool.BaseTool
	ViewAuthoring ViewAuthoring
	Model         ModelConfig
	ChatModel     model.ToolCallingChatModel
	MaxIterations int
	// Retention bounds whole-conversation history. It must be at least
	// MinimumConversationRetention for PruneHistory to run; zero is
	// unconfigured and fails safely at prune time, never at construction.
	Retention time.Duration
	Logger    *slog.Logger
	// HouseholdDigest reads the snapshot starter questions are generated from.
	// Nil leaves starter questions empty, and RefreshStarterQuestions fails.
	HouseholdDigest HouseholdDigestReader
	// TurnTimeout bounds one turn from admission to its final reply. Zero
	// selects DefaultTurnTimeout.
	TurnTimeout time.Duration
}

// ErrAdmissionUnavailable reports that agent turn admission is closed, so
// StopAdmission or Drain has run and new turns are rejected.
var ErrAdmissionUnavailable = errors.New("agent admission is unavailable")

// Service is the household agent: Eino ADK over the Core MCP catalog with
// durable SQLite conversation history.
type Service struct {
	database      *sql.DB
	queries       *dbsqlc.Queries
	chatModel     model.ToolCallingChatModel
	provider      Provider
	tools         []tool.BaseTool
	viewAuthoring *composeViewContract
	skills        embeddedSkills
	maxIterations int
	retention     time.Duration
	logger        *slog.Logger

	// householdDigest reads the snapshot for starter question generation.
	householdDigest HouseholdDigestReader
	// starterQuestions is the cache HTTP reads while a pass replaces it.
	starterQuestions atomic.Pointer[StarterQuestions]
	// starterPassTimeout bounds one starter question pass.
	starterPassTimeout time.Duration
	// starterMu guards starterRefresh, the pass later callers join.
	starterMu      sync.Mutex
	starterRefresh *starterQuestionRefresh

	// admission gates new turns and tracks admitted ones for Drain.
	admission *lifecycle.AdmissionGroup
	// turnsMu guards turns, whose cancel functions let Drain cancel a running
	// turn before joining it through admission.
	turnsMu  sync.Mutex
	turns    map[uint64]context.CancelFunc
	nextTurn uint64

	// gatesMu guards gates, which serialize turns per conversation so two
	// clients cannot build the same history snapshot or interleave rows.
	gatesMu sync.Mutex
	gates   map[string]*conversationGate

	// turnTimeout bounds one turn; zero selects DefaultTurnTimeout.
	turnTimeout time.Duration
	// turnStatesMu guards turnStates, each conversation's latest turn state.
	turnStatesMu sync.Mutex
	turnStates   map[string]TurnState
}

// conversationGate is one conversation's turn semaphore: token admits one turn,
// and refs counts the turns holding or waiting on it so an idle conversation
// drops its entry instead of accumulating state.
type conversationGate struct {
	token chan struct{}
	refs  int
}

// NewService builds the agent service and its chat model.
func NewService(_ context.Context, config Config) (*Service, error) {
	if err := config.Model.ValidateSettings(); err != nil {
		return nil, err
	}
	switch {
	case config.DB == nil:
		return nil, errors.New("agent database is required")
	case len(config.Tools) == 0 && config.ViewAuthoring == nil:
		return nil, errors.New("agent tools are required")
	case config.MaxIterations < 0:
		return nil, errors.New("agent max_iterations must not be negative")
	case config.TurnTimeout < 0:
		return nil, errors.New("agent turn_timeout must not be negative")
	case config.ChatModel == nil && strings.TrimSpace(config.Model.APIKey) == "":
		return nil, errors.New("agent model API key is required")
	case config.ChatModel == nil && strings.TrimSpace(config.Model.Model) == "":
		return nil, errors.New("agent model name is required")
	}
	skills, skillErr := newEmbeddedSkills()
	if skillErr != nil {
		return nil, fmt.Errorf("agent skills: %w", skillErr)
	}
	var authoring *composeViewContract
	if config.ViewAuthoring != nil {
		var err error
		authoring, err = newComposeViewContract(config.ViewAuthoring)
		if err != nil {
			return nil, fmt.Errorf("agent compose_view contract: %w", err)
		}
	}
	chatModel := config.ChatModel
	if chatModel == nil {
		chatModel = newChatModel(config.Model)
	}
	maxIterations := config.MaxIterations
	if maxIterations == 0 {
		maxIterations = defaultMaxIterations
	}
	logger := config.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		database:           config.DB,
		queries:            dbsqlc.New(config.DB),
		chatModel:          chatModel,
		provider:           config.Model.Provider.Effective(),
		tools:              config.Tools,
		viewAuthoring:      authoring,
		skills:             skills,
		maxIterations:      maxIterations,
		retention:          config.Retention,
		logger:             logger,
		householdDigest:    config.HouseholdDigest,
		starterPassTimeout: defaultStarterQuestionPassTimeout,
		turnTimeout:        config.TurnTimeout,
		admission:          lifecycle.NewAdmissionGroup(),
		turns:              make(map[uint64]context.CancelFunc),
		gates:              make(map[string]*conversationGate),
	}, nil
}

// AdmissionOpen reports whether new turns are admitted.
func (service *Service) AdmissionOpen() bool {
	if service.admission == nil {
		return false
	}
	return service.admission.AdmissionOpen()
}

// StopAdmission rejects new turns with [ErrAdmissionUnavailable]. It is
// idempotent and neither waits for nor cancels admitted turns.
func (service *Service) StopAdmission() {
	if service.admission != nil {
		service.admission.CloseAdmission()
	}
}

// Drain closes admission, cancels every active turn, and joins them. A context
// error stops waiting, not the cancellations; admission stays closed.
func (service *Service) Drain(ctx context.Context) error {
	service.StopAdmission()
	service.cancelActiveTurns()
	if service.admission == nil {
		return nil
	}
	return service.admission.Wait(ctx)
}

// acquireTurn reserves one admission slot, or reports that admission is
// closed. A hand-built Service without an admission group counts as closed.
func (service *Service) acquireTurn() (*lifecycle.Reservation, bool) {
	if service.admission == nil {
		return nil, false
	}
	return service.admission.TryAcquire()
}

// trackTurn records one active turn's cancel function for Drain and returns its
// handle.
func (service *Service) trackTurn(cancel context.CancelFunc) uint64 {
	service.turnsMu.Lock()
	defer service.turnsMu.Unlock()
	if service.turns == nil {
		service.turns = make(map[uint64]context.CancelFunc)
	}
	service.nextTurn++
	service.turns[service.nextTurn] = cancel
	return service.nextTurn
}

// untrackTurn forgets a finished turn.
func (service *Service) untrackTurn(id uint64) {
	service.turnsMu.Lock()
	defer service.turnsMu.Unlock()
	delete(service.turns, id)
}

// cancelActiveTurns cancels every registered turn. Cancellation is idempotent,
// so a turn that finished while the snapshot was taken is unaffected.
func (service *Service) cancelActiveTurns() {
	service.turnsMu.Lock()
	cancels := make([]context.CancelFunc, 0, len(service.turns))
	for _, cancel := range service.turns {
		cancels = append(cancels, cancel)
	}
	service.turnsMu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
}

// acquireConversationTurn waits for the conversation's turn slot and returns
// its release function. Waiting honors ctx, so Drain cancels a queued turn
// instead of letting it start after the running turn ends.
func (service *Service) acquireConversationTurn(ctx context.Context, conversationID string) (func(), error) {
	service.gatesMu.Lock()
	if service.gates == nil {
		service.gates = make(map[string]*conversationGate)
	}
	gate := service.gates[conversationID]
	if gate == nil {
		gate = &conversationGate{token: make(chan struct{}, 1)}
		service.gates[conversationID] = gate
	}
	gate.refs++
	service.gatesMu.Unlock()

	select {
	case gate.token <- struct{}{}:
		return func() { service.releaseConversationTurn(conversationID, gate) }, nil
	case <-ctx.Done():
		service.releaseConversationRef(conversationID, gate)
		return nil, ctx.Err()
	}
}

// turnWaiting reports whether another turn waits for the conversation's slot
// while the caller holds it, so the conversation stays busy after the current
// turn ends.
func (service *Service) turnWaiting(conversationID string) bool {
	service.gatesMu.Lock()
	defer service.gatesMu.Unlock()
	gate := service.gates[conversationID]
	return gate != nil && gate.refs > 1
}

// releaseConversationTurn frees the slot and forgets this turn's interest in
// the conversation.
func (service *Service) releaseConversationTurn(conversationID string, gate *conversationGate) {
	<-gate.token
	service.releaseConversationRef(conversationID, gate)
}

// releaseConversationRef drops one turn's interest in a conversation gate and
// removes the gate when no turn holds or waits on it.
func (service *Service) releaseConversationRef(conversationID string, gate *conversationGate) {
	service.gatesMu.Lock()
	defer service.gatesMu.Unlock()
	gate.refs--
	if gate.refs == 0 && service.gates[conversationID] == gate {
		delete(service.gates, conversationID)
		// No turn holds or waits for the conversation, so a running state left
		// for a turn that never started is stale. The gate lock keeps a new turn
		// from starting before it is removed.
		service.clearRunningState(conversationID)
	}
}

// Conversation is one durable agent conversation.
type Conversation struct {
	ID        string
	CreatedAt time.Time
}

// StoredMessage is one persisted conversation row, decoded for readers.
type StoredMessage struct {
	ID                int64
	Role              string
	Content           string
	ToolCalls         []string
	Calls             []ToolCall
	ToolCallID        string
	ToolName          string
	Artifacts         []Artifact
	ViewContext       json.RawMessage
	AutomationContext json.RawMessage
	Answer            *QuestionAnswer
	CreatedAt         time.Time
}

// Turn is the result of one user message: the assistant's reply text plus the
// tool names the turn called, in order.
type Turn struct {
	Reply     string
	ToolCalls []string
	Artifacts []Artifact
}

// ToolCall is the public projection of a native assistant call.
type ToolCall struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// CreateConversation opens one durable conversation and returns its ID.
func (service *Service) CreateConversation(ctx context.Context) (Conversation, error) {
	raw, err := uuid.NewV7()
	if err != nil {
		return Conversation{}, fmt.Errorf("agent conversation id: %w", err)
	}
	conversation := Conversation{
		ID:        conversationIDPrefix + strings.ReplaceAll(raw.String(), "-", ""),
		CreatedAt: time.Now().UTC(),
	}
	err = service.queries.CreateConversation(ctx, dbsqlc.CreateConversationParams{
		ID:        conversation.ID,
		CreatedAt: encodeAgentTimestamp(conversation.CreatedAt),
	})
	if err != nil {
		return Conversation{}, fmt.Errorf("agent create conversation: %w", err)
	}
	return conversation, nil
}

// History reads one conversation back oldest-first.
func (service *Service) History(ctx context.Context, conversationID string) ([]StoredMessage, error) {
	if err := service.requireConversation(ctx, conversationID); err != nil {
		return nil, err
	}
	rows, err := service.queries.ListMessages(ctx, dbsqlc.ListMessagesParams{ConversationID: conversationID})
	if err != nil {
		return nil, fmt.Errorf("agent history: %w", err)
	}
	var history []StoredMessage
	for _, row := range rows {
		stored, decodeErr := storedMessageFromRow(row)
		if decodeErr != nil {
			return nil, decodeErr
		}
		history = append(history, stored)
	}
	return history, nil
}

// ConversationSummary is one conversation list row with its sidebar display
// fields.
type ConversationSummary struct {
	Automation    *ConversationAutomation
	ID            string
	CreatedAt     time.Time
	MessageCount  int
	LastMessageAt *time.Time
	Preview       string
}

// ListConversations reads every conversation newest-activity-first for the
// dashboard sidebar.
func (service *Service) ListConversations(ctx context.Context) ([]ConversationSummary, error) {
	rows, err := service.queries.ListConversationSummaries(ctx)
	if err != nil {
		return nil, fmt.Errorf("agent list conversations: %w", err)
	}
	var summaries []ConversationSummary
	for _, row := range rows {
		summary, decodeErr := conversationSummaryFromRow(row)
		if decodeErr != nil {
			return nil, decodeErr
		}
		summaries = append(summaries, summary)
	}
	return summaries, nil
}

// SendMessage runs one turn over the conversation without streaming events.
func (service *Service) SendMessage(ctx context.Context, conversationID string, input MessageInput) (Turn, error) {
	return service.SendMessageWithEvents(ctx, conversationID, input, nil)
}

// SendMessageWithEvents admits one turn and reports turn.started/tool.started/
// tool.finished/turn.finished (or turn.failed) through emit while the caller
// waits. A nil emit disables events; persistence is identical either way, so
// the blocking POST and the stream rebuild the same rows.
//
// The turn runs under its own context: it keeps the caller's values but not its
// cancellation, and ends at the turn deadline or when Drain cancels it. When
// ctx ends first, the caller stops receiving events and gets a
// TurnContinuesError while the turn finishes on its own; its outcome is in the
// conversation's history and TurnState.
func (service *Service) SendMessageWithEvents(
	ctx context.Context,
	conversationID string, messageInput MessageInput,
	emit func(TurnEvent),
) (Turn, error) {
	if err := validateMessageInput(messageInput); err != nil {
		return Turn{}, err
	}
	reservation, admitted := service.acquireTurn()
	if !admitted {
		// Close the streamed turn even if admission closed after the transport
		// pre-check, so an SSE client always sees a terminal event.
		emitTurnFailed(emit, ErrAdmissionUnavailable)
		return Turn{}, ErrAdmissionUnavailable
	}
	listener := newTurnListener(emit)
	defer listener.detach()
	// Drain cancels this context and joins the turn before admission releases.
	// Completed messages remain evidence even when a later call is interrupted.
	turnCtx, cancelTurn := service.turnContext(ctx)
	turnID := service.trackTurn(cancelTurn)
	// A turn admitted just before admission closed can register after Drain's
	// cancel sweep; cancel it here so Drain's join is also a cancellation.
	if !service.AdmissionOpen() {
		cancelTurn()
	}
	type outcome struct {
		turn Turn
		err  error
	}
	done := make(chan outcome, 1)
	go func() {
		defer reservation.Release()
		defer service.untrackTurn(turnID)
		defer cancelTurn()
		spanCtx, span := startTurnSpan(turnCtx)
		turn, err := service.runTurn(spanCtx, conversationID, messageInput, listener)
		span.End()
		done <- outcome{turn: turn, err: err}
	}()
	select {
	case result := <-done:
		return result.turn, result.err
	case <-ctx.Done():
		select {
		case result := <-done:
			return result.turn, result.err
		default:
			return Turn{}, TurnContinuesError{err: ctx.Err()}
		}
	}
}

// runTurn runs one admitted turn to its end under turnCtx and records the
// conversation's TurnState: running once the turn holds the conversation,
// cleared when it finishes or Drain cancels it, failed otherwise.
func (service *Service) runTurn(
	turnCtx context.Context,
	conversationID string, messageInput MessageInput,
	listener *turnListener,
) (Turn, error) {
	var started *time.Time
	// trace is created once the turn reaches the agent runner; failures before
	// that report no accumulated usage.
	var trace *turnTrace
	fail := func(stage string, err error) (Turn, error) {
		return Turn{}, service.failTurn(
			turnCtx, conversationID, started, messageInput.Text, stage, err, listener, trace,
		)
	}
	// Serialize turns within one conversation: two clients submitting at once
	// would otherwise rebuild the same history snapshot and interleave their
	// user, tool, and assistant rows.
	queueContext, queueSpan := startQueueSpan(turnCtx)
	releaseTurn, gateErr := service.acquireConversationTurn(queueContext, conversationID)
	queueSpan.End()
	if gateErr != nil {
		return fail(turnStageQueue, gateErr)
	}
	defer releaseTurn()
	// An unknown conversation never runs, so it records no state. Neither does
	// an answer to a Question that is no longer open: a second tab's pick must
	// not mark the conversation's turn failed.
	if err := service.requireConversation(turnCtx, conversationID); err != nil {
		return fail(turnStageHistory, err)
	}
	recordTurnConversation(turnCtx, conversationID)
	if err := service.checkQuestionAnswer(turnCtx, conversationID, messageInput.Answer); err != nil {
		return fail(turnStageHistory, err)
	}
	startedAt := time.Now().UTC()
	started = &startedAt
	service.setTurnState(conversationID, TurnState{State: TurnStateRunning, StartedAt: startedAt})
	history, err := service.loadModelMessages(turnCtx, conversationID)
	if err != nil {
		return fail(turnStageHistory, err)
	}
	if err = service.checkConversationProvider(turnCtx, conversationID); err != nil {
		return fail(turnStageHistory, err)
	}
	userMessage := newUserMessage(messageInput, service.provider)
	if persistErr := service.persistMessage(turnCtx, conversationID, userMessage); persistErr != nil {
		return fail(turnStagePersist, persistErr)
	}
	listener.send(TurnEvent{Type: EventTurnStarted})
	input, err := prepareTurnInput(history, userMessage)
	if err != nil {
		return fail(turnStageHistory, err)
	}
	trace = &turnTrace{service: service, conversationID: conversationID, emit: listener.send}
	agentRunner, err := service.newAgentRunner(turnCtx, trace, messageInput)
	if err != nil {
		return fail(turnStageRunner, err)
	}
	modelCtx := withModelConversation(turnCtx, conversationID)
	runErr := consumeRunner(agentRunner.Run(withToolPreparing(modelCtx, trace.preparing), input))
	// A Question asked on the last allowed iteration leaves no iteration for the
	// call that would close the turn. The Question still ends the turn.
	if errors.Is(runErr, adk.ErrExceedMaxIterations) && trace.questionAsked() && trace.failure(nil) == nil {
		runErr, trace.final = nil, questionClosing()
	}
	runErr = trace.failure(runErr)
	if runErr != nil {
		return fail(runnerFailureStage(runErr), runErr)
	}
	if trace.final == nil {
		return fail(turnStageRunner, errors.New("agent turn: empty runner response"))
	}
	turn := Turn{Reply: trace.final.Content, ToolCalls: trace.tools, Artifacts: trace.committedArtifacts()}
	if !service.turnWaiting(conversationID) {
		service.clearTurnState(conversationID)
	}
	listener.send(TurnEvent{Type: EventTurnFinished, Reply: turn.Reply, ToolCalls: turn.ToolCalls})
	service.completeTurn(turnCtx, conversationID, completionWithUsage(turnCompletion{
		status: turnStatusCompleted, started: started,
	}, trace))
	return turn, nil
}

// failTurn classifies a turn failure, logs unexpected ones, records the
// conversation's TurnState, reports the terminal outcome, and tells the
// listener. started is nil until the turn holds the conversation; prompt is
// the turn's own message, kept with a failed state because the turn may fail
// before saving it. It returns the classified error.
func (service *Service) failTurn(
	turnCtx context.Context,
	conversationID string,
	started *time.Time,
	prompt string,
	stage string,
	err error,
	listener *turnListener,
	trace *turnTrace,
) error {
	completion := turnCompletion{status: turnStatusFailed, stage: stage, started: started}
	switch {
	case errors.Is(turnCtx.Err(), context.DeadlineExceeded):
		err = turnDeadlineError{err: err}
		completion.stage = turnStageDeadline
		service.logTurnFailure(turnCtx, conversationID, turnStageDeadline, err)
	case requestdiag.IsCallerCancellation(turnCtx, err):
		err = turnCancellationError{err: err}
		completion.status = turnStatusCancelled
		completion.stage = ""
	default:
		service.logTurnFailure(turnCtx, conversationID, stage, err)
	}
	if completion.status == turnStatusFailed {
		completion.errorCode = turnFailureCode(err)
	}
	switch {
	case started == nil:
		// The turn never held the conversation; releasing the gate clears any
		// running state it was waiting behind.
	case service.turnWaiting(conversationID):
		// The next turn's state replaces this one when it starts; until then
		// the conversation is still busy.
	case errors.As(err, &turnCancellationError{}):
		service.clearTurnState(conversationID)
	default:
		service.setTurnState(conversationID, TurnState{
			State: TurnStateFailed, StartedAt: *started, Error: turnFailureText(err), Prompt: prompt,
		})
	}
	service.completeTurn(turnCtx, conversationID, completionWithUsage(completion, trace))
	emitTurnFailed(listener.send, err)
	return err
}

// emitTurnFailed closes a streamed turn with the opaque text for err, so an SSE
// client always sees a terminal event even when the turn never ran. A nil emit
// disables events.
func emitTurnFailed(emit func(TurnEvent), err error) {
	if emit == nil {
		return
	}
	emit(TurnEvent{Type: EventTurnFailed, Error: turnFailureText(err)})
}

// turnFailureText maps a turn error to client text, mirroring the Huma
// boundary: unknown conversations, closed admission, and cancellation name
// themselves, everything else is opaque.
func turnFailureText(err error) string {
	var invalid messageTextError
	switch {
	case errors.As(err, &invalid):
		return invalid.detail
	case errors.Is(err, ErrConversationNotFound):
		return "agent conversation not found"
	case errors.Is(err, ErrAdmissionUnavailable):
		return "agent admission is unavailable"
	case errors.As(err, &turnCancellationError{}):
		return "agent turn canceled"
	case errors.As(err, &turnDeadlineError{}):
		return "agent turn timed out"
	case errors.As(err, &TurnContinuesError{}):
		return "agent turn continues in the background"
	default:
		return "agent turn failed"
	}
}

// ConversationExists reports whether a conversation row exists.
func (service *Service) ConversationExists(ctx context.Context, conversationID string) (bool, error) {
	err := service.requireConversation(ctx, conversationID)
	if errors.Is(err, ErrConversationNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// Turn failure stages recorded with agent.turn_failed: the fixed operation
// that failed, so a log reader never needs the raw error text.
const (
	turnStageQueue   = "queue"
	turnStageHistory = "history"
	turnStagePersist = "persist"
	turnStageModel   = "model"
	turnStageTool    = "tool"
	turnStageRunner  = "runner"
	// turnStageDeadline is logged when a turn outlives its own deadline,
	// whichever operation was running at the time.
	turnStageDeadline = "deadline"
)

// turnFailureCode classifies one turn failure for logs. Provider, tool, and
// persistence error text can carry prompts, arguments, or rejected household
// values, so only this fixed code and the stage cross into a log record.
func turnFailureCode(err error) string {
	switch {
	case errors.Is(err, ErrConversationNotFound):
		return "conversation_not_found"
	case errors.Is(err, ErrAdmissionUnavailable):
		return "admission_unavailable"
	case errors.As(err, &turnDeadlineError{}):
		return "turn_deadline_exceeded"
	case errors.As(err, &tracePersistError{}):
		return "trace_persist_failed"
	case errors.As(err, &toolCallError{}):
		return "tool_call_failed"
	case errors.Is(err, errModelResponseInvalid):
		return "model_response_invalid"
	case errors.As(err, &modelError{}):
		return "model_call_failed"
	default:
		return "turn_failed"
	}
}

// logTurnFailure records the cause server-side only; it never crosses the
// HTTP boundary, mirroring the MCP error-mapping posture. docs/guides/logging.md
// forbids raw error strings here, so the record carries fixed codes instead.
func (service *Service) logTurnFailure(ctx context.Context, conversationID, stage string, err error) {
	attrs := []slog.Attr{
		slog.String("event", "agent.turn_failed"),
		slog.String("conversation_id", conversationID),
		slog.String("stage", stage),
		slog.String("error_code", turnFailureCode(err)),
	}
	if errors.As(err, &modelError{}) {
		attrs = append(attrs, modelFailureAttrs(err)...)
	}
	service.logger.LogAttrs(ctx, slog.LevelError, "agent turn failed", attrs...)
}

// modelFailureCode names why a model call failed using a fixed value only: the
// provider's HTTP status class or the rule the adapter rejected a response for.
// Provider error text can quote prompts or credentials and is never recorded.
func modelFailureCode(err error) string {
	var rejected modelResponseError
	var status *openai.Error
	var streamFailure *ssestream.StreamError
	switch {
	case errors.Is(err, errModelResponseInvalid):
		return "empty_response"
	case errors.As(err, &rejected):
		return rejected.reason
	case errors.As(err, &status):
		return "provider_status"
	case errors.As(err, &streamFailure):
		return providerStreamError
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline_exceeded"
	case errors.Is(err, context.Canceled):
		return "canceled"
	default:
		return "unclassified"
	}
}

// modelFailureAttrs reports the fixed model failure code and, for a provider
// status, its HTTP status.
func modelFailureAttrs(err error) []slog.Attr {
	attrs := []slog.Attr{slog.String("model_failure", modelFailureCode(err))}
	if status, ok := errors.AsType[*openai.Error](err); ok {
		attrs = append(attrs, slog.Int("provider_status", status.StatusCode))
	}
	return attrs
}

// requireConversation maps a missing conversation row to the 404 sentinel.
func (service *Service) requireConversation(ctx context.Context, conversationID string) error {
	if _, err := service.queries.GetConversation(ctx, dbsqlc.GetConversationParams{ID: conversationID}); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrConversationNotFound
		}
		return fmt.Errorf("agent conversation: %w", err)
	}
	return nil
}

// historyRow is one prepared model message and its encoded byte cost.
type historyRow struct {
	role    string
	bytes   int
	message *schema.Message
}

// loadModelMessages rebuilds the next turn's input from the newest complete
// turns inside the history budgets. Whole-conversation retention prunes only
// idle conversations, so an active conversation needs this bound of its own:
// without it every turn resends every row and full tool result until the provider
// rejects the request, after which that conversation can never finish a turn.
func (service *Service) loadModelMessages(ctx context.Context, conversationID string) ([]*schema.Message, error) {
	if err := service.requireConversation(ctx, conversationID); err != nil {
		return nil, err
	}
	rows, err := service.queries.ListRecentMessageJson(ctx, dbsqlc.ListRecentMessageJsonParams{
		ConversationID: conversationID,
		Limit:          historyRowBudget,
	})
	if err != nil {
		return nil, fmt.Errorf("agent history: %w", err)
	}
	// Rows arrive newest-first so the budget can be applied without loading the
	// whole conversation.
	decoded := make([]historyRow, 0, len(rows))
	for _, row := range rows {
		message, decodeErr := historyMessageFromRow(row)
		if decodeErr != nil {
			return nil, decodeErr
		}
		decoded = append(decoded, message)
	}
	return boundConversationHistory(decoded), nil
}

// boundConversationHistory selects the newest rows inside historyByteBudget and
// returns them oldest-first for the model. It drops any window without a user
// message: the turn appends its own user message, and history that opened with
// a tool result whose assistant tool call was cut would be rejected as an
// incomplete sequence.
func boundConversationHistory(rows []historyRow) []*schema.Message {
	return boundConversationHistoryWithin(rows, historyByteBudget, true)
}

// prepareTurnInput includes the prepared current message in the existing
// history budget, without truncating user data to make it fit.
func prepareTurnInput(history []*schema.Message, userMessage *schema.Message) ([]*schema.Message, error) {
	prepared := prepareModelMessage(userMessage)
	encoded, err := json.Marshal(prepared)
	if err != nil {
		return nil, fmt.Errorf("agent model input: %w", err)
	}
	if len(encoded) > historyByteBudget {
		return nil, messageTextError{detail: "agent model input exceeds history budget"}
	}
	history, err = fitModelHistory(history, historyByteBudget-len(encoded))
	if err != nil {
		return nil, err
	}
	return append(history, prepared), nil
}

// fitModelHistory reserves the current user message's encoded cost before
// selecting whole prior turns; it never truncates a message or its context.
func fitModelHistory(history []*schema.Message, remaining int) ([]*schema.Message, error) {
	rows := make([]historyRow, 0, len(history))
	for _, message := range slices.Backward(history) {
		raw, err := json.Marshal(message)
		if err != nil {
			return nil, fmt.Errorf("agent history: %w", err)
		}
		rows = append(rows, historyRow{role: string(message.Role), bytes: len(raw), message: message})
	}
	return boundConversationHistoryWithin(rows, remaining, false), nil
}

func boundConversationHistoryWithin(rows []historyRow, budget int, allowOversizedFirst bool) []*schema.Message {
	kept := 0
	var bytes int
	for kept < len(rows) {
		next := bytes + rows[kept].bytes
		if next > budget && (!allowOversizedFirst || kept > 0) {
			break
		}
		bytes = next
		kept++
	}
	start := -1
	for index := range kept {
		if rows[index].role == string(schema.User) {
			start = index
		}
	}
	if start < 0 {
		return nil
	}
	history := make([]*schema.Message, 0, start+1)
	for index := start; index >= 0; index-- {
		history = append(history, rows[index].message)
	}
	return history
}

// persistMessage appends one message to a conversation.
func (service *Service) persistMessage(ctx context.Context, conversationID string, message *schema.Message) error {
	_, err := service.persistMessageWithID(ctx, conversationID, message)
	return err
}

// persistMessageWithID returns the row identity from the insertion itself.
func (service *Service) persistMessageWithID(
	ctx context.Context,
	conversationID string,
	message *schema.Message,
) (int64, error) {
	raw, err := json.Marshal(message)
	if err != nil {
		return 0, fmt.Errorf("agent persist message: %w", err)
	}
	id, err := service.queries.InsertMessage(ctx, dbsqlc.InsertMessageParams{
		ConversationID: conversationID,
		Role:           string(message.Role),
		MessageJson:    string(raw),
		CreatedAt:      encodeAgentTimestamp(time.Now()),
	})
	if err != nil {
		return 0, fmt.Errorf("agent persist message: %w", err)
	}
	return id, nil
}
