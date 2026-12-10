package devices

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"go.opentelemetry.io/otel/attribute"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	"github.com/mholtzscher/hearth/internal/process/lifecycle"
)

const commandPersistenceTimeout = 5 * time.Second

// CommandExecutionError identifies a Command that was durably created before
// its lifecycle failed.
type CommandExecutionError struct {
	CommandID CommandID
	Err       error
}

func (err *CommandExecutionError) Error() string {
	return fmt.Sprintf("command %s: %v", err.CommandID, err.Err)
}

func (err *CommandExecutionError) Unwrap() error { return err.Err }

// ValidateCommandReference checks Entity existence and current Operation support
// without parameters, writes, identities, or control eligibility checks.
// Concrete parameters still require ValidateCommand before execution.
func (service *Service) ValidateCommandReference(
	ctx context.Context,
	entityID EntityID,
	operationName OperationName,
) error {
	if _, err := ParseEntityID(string(entityID)); err != nil {
		return fmt.Errorf("%w: parse entity ID: %w", ErrInvalidCommand, err)
	}
	if !operationNamePattern.MatchString(string(operationName)) {
		return fmt.Errorf("%w: operation name is not subject-safe", ErrInvalidCommand)
	}
	view, err := service.stores.Reads.GetEntity(ctx, entityID)
	if err != nil {
		return err
	}
	if err = service.catalog.validateCommandReference(view.Entity, operationName); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidCommand, err)
	}
	return nil
}

// ValidateCommand validates current support without generating identities, writing,
// checking control eligibility, or dispatching. Returned parameters are owned by the caller.
func (service *Service) ValidateCommand(ctx context.Context, input CommandInput) (CommandParameters, error) {
	_, resolved, err := service.validateCommand(ctx, input)
	if err != nil {
		return nil, err
	}
	return append(CommandParameters(nil), resolved.Parameters...), nil
}

func (service *Service) validateCommand(ctx context.Context, input CommandInput) (Entity, ResolvedCommand, error) {
	if input.ID != "" {
		if _, err := ParseCommandID(string(input.ID)); err != nil {
			return Entity{}, ResolvedCommand{}, fmt.Errorf("%w: parse command ID: %w", ErrInvalidCommand, err)
		}
	}
	if input.CorrelationID != "" {
		if _, err := ParseCorrelationID(string(input.CorrelationID)); err != nil {
			return Entity{}, ResolvedCommand{}, fmt.Errorf("%w: parse correlation ID: %w", ErrInvalidCommand, err)
		}
	}
	if _, err := ParseEntityID(string(input.EntityID)); err != nil {
		return Entity{}, ResolvedCommand{}, fmt.Errorf("%w: parse entity ID: %w", ErrInvalidCommand, err)
	}
	if !operationNamePattern.MatchString(string(input.OperationName)) {
		return Entity{}, ResolvedCommand{}, fmt.Errorf("%w: operation name is not subject-safe", ErrInvalidCommand)
	}
	if err := validateCommandParameters(input.Parameters); err != nil {
		return Entity{}, ResolvedCommand{}, fmt.Errorf("%w: %w", ErrInvalidCommand, err)
	}
	view, err := service.stores.Reads.GetEntity(ctx, input.EntityID)
	if err != nil {
		return Entity{}, ResolvedCommand{}, err
	}
	resolved, err := service.catalog.ResolveCommand(view.Entity, input.OperationName, input.Parameters)
	if err != nil {
		return Entity{}, ResolvedCommand{}, fmt.Errorf("%w: %w", ErrInvalidCommand, err)
	}
	return view.Entity, resolved, nil
}

// ExecuteCommand persists Command identity before dispatch. Caller cancellation
// stops waiting, not the admitted worker; Drain joins that worker.
// Closed admission returns ErrCommandUnavailable.
func (service *Service) ExecuteCommand(ctx context.Context, input CommandInput) (CommandResult, error) {
	ctx, span := startCommandSpan(ctx)
	result, err := service.executeCommand(ctx, input)
	endCommandSpan(span, input, result, err)
	return result, err
}

func (service *Service) executeCommand(ctx context.Context, input CommandInput) (CommandResult, error) {
	reservation, admitted := service.commandAdmission.TryAcquire()
	if !admitted {
		return CommandResult{}, ErrCommandUnavailable
	}
	return service.executeAdmittedCommand(ctx, input, reservation)
}

// executeAdmittedCommand waits for the worker or caller cancellation.
// Immediately terminal Commands are logged after reservation release.
func (service *Service) executeAdmittedCommand(
	ctx context.Context,
	input CommandInput,
	reservation *lifecycle.Reservation,
) (CommandResult, error) {
	command, completed, err := service.startAdmittedCommand(ctx, input, reservation)
	if err != nil {
		if completed == nil &&
			(command.Status == CommandStatusEntityDisabled || command.Status == CommandStatusAdapterUnhealthy) {
			service.logCommandCreated(ctx, command)
		}
		return CommandResult{}, err
	}

	select {
	case outcome := <-completed:
		return outcome.result, outcome.err
	default:
	}
	select {
	case outcome := <-completed:
		return outcome.result, outcome.err
	case <-ctx.Done():
		return CommandResult{}, ctx.Err()
	}
}

// startAdmittedCommand transfers the reservation to a worker or releases it
// before returning, including for immediately terminal Commands.
func (service *Service) startAdmittedCommand(
	ctx context.Context,
	input CommandInput,
	reservation *lifecycle.Reservation,
) (CommandRecord, <-chan commandOutcome, error) {
	owned := true
	defer func() {
		if owned {
			reservation.Release()
		}
	}()
	entity, resolved, err := service.validateCommand(ctx, input)
	if err != nil {
		return CommandRecord{}, nil, err
	}
	command, err := service.createCommandRecord(ctx, entity, input, resolved)
	if err != nil {
		return CommandRecord{}, nil, err
	}
	if command.Status == CommandStatusEntityDisabled {
		return command, nil, commandExecutionError(command.ID, ErrEntityDisabled)
	}
	if command.Status == CommandStatusAdapterUnhealthy {
		return command, nil, commandExecutionError(command.ID, adapters.ErrAdapterUnhealthy)
	}
	completed := service.spawnCommandWorker(ctx, command, resolved.Outcome, reservation)
	owned = false
	return command, completed, nil
}

// createCommandRecord generates missing identities and persists the Command.
// Reservation ownership remains with startAdmittedCommand.
func (service *Service) createCommandRecord(
	ctx context.Context,
	entity Entity,
	input CommandInput,
	resolved ResolvedCommand,
) (CommandRecord, error) {
	commandID := input.ID
	if commandID == "" {
		generated, err := service.dependencies.NewCommandID()
		if err != nil {
			return CommandRecord{}, fmt.Errorf("generate command ID: %w", err)
		}
		if _, parseErr := ParseCommandID(string(generated)); parseErr != nil {
			return CommandRecord{}, fmt.Errorf("generate command ID: %w", parseErr)
		}
		commandID = generated
	}
	correlationID := input.CorrelationID
	if correlationID == "" {
		generated, err := service.dependencies.NewCorrelationID()
		if err != nil {
			return CommandRecord{}, fmt.Errorf("generate correlation ID: %w", err)
		}
		if _, parseErr := ParseCorrelationID(string(generated)); parseErr != nil {
			return CommandRecord{}, fmt.Errorf("generate correlation ID: %w", parseErr)
		}
		correlationID = generated
	}
	requestedAt, err := service.now()
	if err != nil {
		return CommandRecord{}, err
	}
	command := CommandRecord{
		ID: commandID, EntityID: input.EntityID, AdapterID: entity.AdapterID,
		OperationName: input.OperationName, Parameters: append(CommandParameters(nil), resolved.Parameters...),
		CorrelationID: correlationID, Status: CommandStatusRequested,
		RequestedAt: requestedAt, DeadlineAt: requestedAt.Add(resolved.Deadline),
	}
	command, err = service.stores.Commands.CreateCommand(ctx, command)
	if err != nil {
		return CommandRecord{}, err
	}
	return command, nil
}

// spawnCommandWorker transfers the reservation to a detached worker and returns
// a channel receiving one outcome. It releases explicitly rather than using
// Reservation.Go so a blocked creation log cannot hold Drain.
func (service *Service) spawnCommandWorker(
	ctx context.Context,
	command CommandRecord,
	outcome OutcomeKind,
	reservation *lifecycle.Reservation,
) <-chan commandOutcome {
	waiter := service.addCommandWaiter(command.ID)
	completed := make(chan commandOutcome, 1)
	lifecycleParent := context.WithoutCancel(ctx)
	lifecycleContext, cancel := context.WithDeadline(lifecycleParent, command.DeadlineAt)
	go func() {
		completed <- service.runCommand(lifecycleContext, command, outcome, waiter)
		service.removeCommandWaiter(command.ID)
		cancel()
		reservation.Release()
		// Publish the outcome and release lifecycle resources before a slow
		// diagnostic sink can block this existing worker.
		service.logCommandCreated(lifecycleParent, command)
	}()
	return completed
}

type commandOutcome struct {
	result CommandResult
	err    error
}

func classifyCommandDispatchError(err error) (CommandStatus, CommandFailureCode, error) {
	switch {
	case errors.Is(err, ErrEntityUnavailable):
		return CommandStatusEntityUnavailable, CommandFailureEntityUnavailable, ErrEntityUnavailable
	case errors.Is(err, adapters.ErrAdapterUnhealthy), errors.Is(err, context.DeadlineExceeded):
		return CommandStatusAdapterUnhealthy, CommandFailureAdapterUnhealthy, adapters.ErrAdapterUnhealthy
	default:
		return CommandStatusInternalFailure, CommandFailureInternalError, err
	}
}

func (service *Service) runCommand(
	ctx context.Context,
	command CommandRecord,
	outcome OutcomeKind,
	waiter <-chan CommandResult,
) commandOutcome {
	acceptance, err := service.dispatchCommand(ctx, command)
	if err != nil {
		status, failureCode, outcome := classifyCommandDispatchError(err)
		return service.failCommand(ctx, command, status, failureCode, outcome, waiter)
	}
	if !acceptance.Accepted {
		return service.failCommand(
			ctx,
			command,
			CommandStatusRejected,
			CommandFailureUpstreamRejected,
			ErrUpstreamRejected,
			waiter,
		)
	}

	acceptedAt, err := service.now()
	if err != nil {
		return service.failCommand(ctx, command, CommandStatusInternalFailure, CommandFailureInternalError, err, waiter)
	}
	writeContext, cancel := persistenceContext(ctx)
	err = service.stores.Commands.MarkCommandAccepted(writeContext, command.ID, acceptedAt)
	cancel()
	if err != nil && !errors.Is(err, ErrCommandTerminal) {
		return service.failCommand(ctx, command, CommandStatusInternalFailure, CommandFailureInternalError, err, waiter)
	}

	if outcome == OutcomeDispatched {
		// Persist CommandStatusDispatched with an empty failure code, then
		// return the constructor-validated result with no observation/value.
		return service.completeDispatchedCommand(ctx, command, waiter)
	}
	// OutcomeObserved alone continues into the existing waiter/timeout path.

	select {
	case result := <-waiter:
		return commandOutcome{result: result}
	default:
	}
	awaitSpan := startAwaitObservationSpan(ctx, command.ID)
	defer awaitSpan.End()
	select {
	case result := <-waiter:
		recordObservationArrived(awaitSpan, result)
		return commandOutcome{result: result}
	case <-ctx.Done():
		awaitSpan.SetAttributes(attribute.String("error.type", string(CommandFailureOutcomeTimeout)))
		completedAt, nowErr := service.now()
		if nowErr != nil {
			return service.failCommand(
				ctx,
				command,
				CommandStatusInternalFailure,
				CommandFailureInternalError,
				nowErr,
				waiter,
			)
		}
		completion := CommandCompletion{
			ID: command.ID, Status: CommandStatusOutcomeTimeout, CompletedAt: completedAt,
			FailureCode: CommandFailureOutcomeTimeout,
		}
		completionContext, cancelCompletion := persistenceContext(ctx)
		completionErr := service.stores.Commands.CompleteCommand(completionContext, completion)
		cancelCompletion()
		if errors.Is(completionErr, ErrCommandTerminal) {
			// A matching Observation committed first and its notification follows
			// that transaction. Preserve the satisfying terminal result.
			select {
			case result := <-waiter:
				return commandOutcome{result: result}
			case <-time.After(commandPersistenceTimeout):
				// No durable outcome was established here and the satisfying
				// result never arrived; the caller may already be gone, so log
				// the diagnostic instead of inventing a terminal status.
				service.logCommandExecutionFailed(ctx, command)
				return commandOutcome{
					err: commandExecutionError(command.ID, errors.New("terminal command outcome was not delivered")),
				}
			}
		}
		if completionErr != nil {
			return service.failCommand(
				ctx,
				command,
				CommandStatusInternalFailure,
				CommandFailureInternalError,
				completionErr,
				waiter,
			)
		}
		return commandOutcome{err: commandExecutionError(command.ID, ErrOutcomeTimeout)}
	}
}

// completeDispatchedCommand durably commits the dispatched terminal outcome
// after adapter acceptance. It is part of the existing runCommand lifecycle,
// not a second lifecycle: acceptance is already persisted above, and this
// step only commits the terminal record. An idempotent same completion is
// success; a competing terminal completion keeps the existing
// ErrCommandTerminal waiter-drain behavior.
func (service *Service) completeDispatchedCommand(
	ctx context.Context,
	command CommandRecord,
	waiter <-chan CommandResult,
) commandOutcome {
	completedAt, err := service.now()
	if err != nil {
		// The completion clock left no durable outcome; the caller may already
		// be gone, so log the diagnostic instead of inventing a status.
		service.logCommandExecutionFailed(ctx, command)
		return commandOutcome{err: commandExecutionError(command.ID, err)}
	}
	writeContext, cancel := persistenceContext(ctx)
	err = service.stores.Commands.CompleteCommand(writeContext, CommandCompletion{
		ID: command.ID, Status: CommandStatusDispatched, CompletedAt: completedAt,
	})
	cancel()
	if errors.Is(err, ErrCommandTerminal) {
		// A competing terminal completion committed first. Preserve whatever
		// durable outcome its notification carries.
		select {
		case result := <-waiter:
			return commandOutcome{result: result}
		case <-time.After(commandPersistenceTimeout):
			service.logCommandExecutionFailed(ctx, command)
			return commandOutcome{
				err: commandExecutionError(command.ID, errors.New("terminal command outcome was not delivered")),
			}
		}
	}
	if err != nil {
		service.logCommandExecutionFailed(ctx, command)
		return commandOutcome{err: commandExecutionError(command.ID, err)}
	}
	result, err := NewCommandResult(command.ID, OutcomeDispatched, nil, nil)
	if err != nil {
		service.logCommandExecutionFailed(ctx, command)
		return commandOutcome{err: commandExecutionError(command.ID, err)}
	}
	return commandOutcome{result: result}
}

func (service *Service) dispatchCommand(
	ctx context.Context,
	command CommandRecord,
) (CommandAcceptance, error) {
	if service.sender == nil {
		return CommandAcceptance{}, errors.New("command sender is not configured")
	}
	if command.RuntimeID == nil {
		return CommandAcceptance{}, adapters.ErrAdapterUnhealthy
	}
	service.commandScopedLogger(command).DebugContext(ctx, "command dispatching",
		slog.String(commandEventKey, "command.dispatched"),
	)
	return service.sender.Send(ctx, command.AdapterID, *command.RuntimeID, CommandRequest{
		ID: command.ID, CorrelationID: command.CorrelationID, EntityID: command.EntityID,
		OperationName: command.OperationName, Parameters: append(CommandParameters(nil), command.Parameters...),
		Deadline: command.DeadlineAt,
	})
}

func (service *Service) failCommand(
	ctx context.Context,
	command CommandRecord,
	status CommandStatus,
	failureCode CommandFailureCode,
	outcome error,
	waiter <-chan CommandResult,
) commandOutcome {
	completedAt, err := service.now()
	if err != nil {
		// The failure clock left no durable outcome; the caller may already
		// be gone, so log the diagnostic instead of inventing a status.
		service.logCommandExecutionFailed(ctx, command)
		return commandOutcome{err: commandExecutionError(command.ID, err)}
	}
	// persistenceContext drops the caller's cancellation and deadline but keeps
	// the trace, so the terminal write stays visible in the Command's trace.
	writeContext, cancel := persistenceContext(ctx)
	err = service.stores.Commands.CompleteCommand(writeContext, CommandCompletion{
		ID: command.ID, Status: status, CompletedAt: completedAt, FailureCode: failureCode,
	})
	cancel()
	if errors.Is(err, ErrCommandTerminal) {
		// A matching Observation committed first and its notification follows
		// that transaction. Preserve the satisfying terminal result.
		select {
		case result := <-waiter:
			return commandOutcome{result: result}
		case <-time.After(commandPersistenceTimeout):
			// No durable outcome was established here and the satisfying
			// result never arrived; the caller may already be gone, so log
			// the diagnostic instead of inventing a terminal status.
			service.logCommandExecutionFailed(ctx, command)
			return commandOutcome{
				err: commandExecutionError(command.ID, errors.New("terminal command outcome was not delivered")),
			}
		}
	}
	if err != nil {
		// The persistence write left no durable outcome; the caller may
		// already be gone, so log the diagnostic instead of inventing
		// a status.
		service.logCommandExecutionFailed(ctx, command)
		return commandOutcome{err: commandExecutionError(command.ID, err)}
	}
	if status == CommandStatusInternalFailure {
		// The internal failure persisted, but the caller may already be
		// gone and the returned error swallowed, so leave a safe
		// diagnostic. No status is logged: the durable outcome belongs
		// to the command API and persistence.
		service.logCommandExecutionFailed(ctx, command)
	}
	return commandOutcome{err: commandExecutionError(command.ID, outcome)}
}

func (service *Service) now() (time.Time, error) {
	now := service.dependencies.Now().UTC()
	if now.IsZero() {
		return time.Time{}, errors.New("command clock returned zero time")
	}
	return now, nil
}

func (service *Service) addCommandWaiter(id CommandID) chan CommandResult {
	service.waiters.mutex.Lock()
	defer service.waiters.mutex.Unlock()
	waiter := make(chan CommandResult, 1)
	service.waiters.byID[id] = waiter
	return waiter
}

func (service *Service) removeCommandWaiter(id CommandID) {
	service.waiters.mutex.Lock()
	defer service.waiters.mutex.Unlock()
	delete(service.waiters.byID, id)
}

func (service *Service) notifyCommand(result CommandResult) {
	service.waiters.mutex.Lock()
	waiter := service.waiters.byID[result.CommandID]
	service.waiters.mutex.Unlock()
	if waiter == nil {
		return
	}
	select {
	case waiter <- result:
	default:
	}
}

func persistenceContext(parent context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(parent), commandPersistenceTimeout)
}

func commandExecutionError(id CommandID, err error) error {
	return &CommandExecutionError{CommandID: id, Err: err}
}

func validateCommandParameters(parameters CommandParameters) error {
	if !json.Valid(parameters) {
		return errors.New("parameters must contain one valid JSON value")
	}
	decoder := json.NewDecoder(bytes.NewReader(parameters))
	decoder.UseNumber()
	var object map[string]any
	if err := decoder.Decode(&object); err != nil || object == nil {
		return errors.New("parameters must be a JSON object")
	}
	return nil
}
