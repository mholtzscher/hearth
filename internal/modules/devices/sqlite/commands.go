package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	"github.com/mholtzscher/hearth/internal/modules/devices"
	"github.com/mholtzscher/hearth/internal/modules/devices/sqlite/dbsqlc"
)

func (repository *DeviceRepository) CreateCommand(
	ctx context.Context,
	command devices.CommandRecord,
) (devices.CommandRecord, error) {
	if command.Status != devices.CommandStatusRequested || command.AcceptedAt != nil || command.CompletedAt != nil ||
		command.OutcomeObservationID != nil ||
		command.FailureCode != nil {
		return devices.CommandRecord{}, errors.New("new command must be in requested status without terminal fields")
	}
	err := repository.transaction(ctx, "command creation", func(transaction *commandTransaction) error {
		resolved, resolveErr := repository.resolveCommandCreation(ctx, transaction.queries, command)
		if resolveErr != nil {
			return resolveErr
		}
		command = resolved
		if createErr := transaction.queries.CreateCommand(ctx, dbsqlc.CreateCommandParams{
			ID: string(command.ID), EntityID: string(command.EntityID), AdapterID: command.AdapterID,
			RuntimeID: nullableRuntimeID(command.RuntimeID), Operation: string(command.OperationName),
			ParametersJson: string(command.Parameters),
			CorrelationID:  string(command.CorrelationID), Status: string(command.Status),
			RequestedAt: formatSortableTime(command.RequestedAt), DeadlineAt: formatTime(command.DeadlineAt),
			CompletedAt: nullableTime(command.CompletedAt), FailureCode: nullableCommandFailure(command.FailureCode),
		}); createErr != nil {
			// The commands table has only one primary key: id. Do not map UNIQUE
			// violations (such as outcome observation identity) or other constraints.
			type sqliteError interface{ Code() int }
			var databaseError sqliteError
			if errors.As(createErr, &databaseError) && databaseError.Code() == 1555 {
				return fmt.Errorf("create command: %w", devices.ErrCommandIDConflict)
			}
			return fmt.Errorf("create command: %w", createErr)
		}
		if command.CompletedAt != nil {
			transaction.report(devices.CopyCommandRecord(command))
		}
		return nil
	})
	if err != nil {
		return devices.CommandRecord{}, err
	}
	return devices.CopyCommandRecord(command), nil
}

// resolveCommandCreation loads the Command's Entity and Adapter health and
// applies the terminal-at-creation decision. A live Command receives its
// runtime route; no row is written here.
func (repository *DeviceRepository) resolveCommandCreation(
	ctx context.Context,
	queries *dbsqlc.Queries,
	command devices.CommandRecord,
) (devices.CommandRecord, error) {
	entity, err := queries.GetEntity(ctx, dbsqlc.GetEntityParams{ID: string(command.EntityID)})
	if errors.Is(err, sql.ErrNoRows) {
		return devices.CommandRecord{}, devices.ErrEntityNotFound
	}
	if err != nil {
		return devices.CommandRecord{}, fmt.Errorf("get entity for command: %w", err)
	}
	command.AdapterID = entity.AdapterID
	if entity.Enabled == 0 {
		completedAt := command.RequestedAt
		failureCode := devices.CommandFailureEntityDisabled
		command.Status = devices.CommandStatusEntityDisabled
		command.CompletedAt = &completedAt
		command.FailureCode = &failureCode
		return command, nil
	}
	instance, healthErr := queries.GetAdapterInstance(
		ctx,
		dbsqlc.GetAdapterInstanceParams{AdapterID: entity.AdapterID},
	)
	if healthErr != nil && !errors.Is(healthErr, sql.ErrNoRows) {
		return devices.CommandRecord{}, fmt.Errorf("get Adapter health for command: %w", healthErr)
	}
	if errors.Is(healthErr, sql.ErrNoRows) || !instance.ActiveRuntimeID.Valid ||
		instance.HealthStatus == string(adapters.AdapterHealthUnhealthy) {
		completedAt := command.RequestedAt
		failureCode := devices.CommandFailureAdapterUnhealthy
		command.Status = devices.CommandStatusAdapterUnhealthy
		command.CompletedAt = &completedAt
		command.FailureCode = &failureCode
		return command, nil
	}
	runtimeID := adapters.RuntimeID(instance.ActiveRuntimeID.String)
	command.RuntimeID = &runtimeID
	return command, nil
}

func (repository *DeviceRepository) GetCommand(
	ctx context.Context,
	id devices.CommandID,
) (devices.CommandRecord, error) {
	row, err := repository.queries.GetCommand(ctx, dbsqlc.GetCommandParams{ID: string(id)})
	if errors.Is(err, sql.ErrNoRows) {
		return devices.CommandRecord{}, devices.ErrCommandNotFound
	}
	if err != nil {
		return devices.CommandRecord{}, fmt.Errorf("get command: %w", err)
	}
	return commandFromRow(row)
}

func (repository *DeviceRepository) MarkCommandAccepted(
	ctx context.Context,
	id devices.CommandID,
	acceptedAt time.Time,
) error {
	queries := repository.queries
	rows, err := queries.MarkCommandAccepted(ctx, dbsqlc.MarkCommandAcceptedParams{
		AcceptedAt: sql.NullString{String: formatTime(acceptedAt), Valid: true}, ID: string(id),
	})
	if err != nil {
		return fmt.Errorf("mark command accepted: %w", err)
	}
	if rows > 0 {
		return nil
	}
	if _, lookupErr := repository.GetCommand(ctx, id); lookupErr != nil {
		return lookupErr
	}
	return devices.ErrCommandTerminal
}

func (repository *DeviceRepository) CompleteCommand(ctx context.Context, completion devices.CommandCompletion) error {
	if !devices.ValidCommandCompletion(completion) {
		return errors.New("invalid command completion")
	}
	return repository.transaction(ctx, "command completion", func(transaction *commandTransaction) error {
		row, err := transaction.queries.GetCommand(ctx, dbsqlc.GetCommandParams{ID: string(completion.ID)})
		if errors.Is(err, sql.ErrNoRows) {
			return devices.ErrCommandNotFound
		}
		if err != nil {
			return fmt.Errorf("get command for completion: %w", err)
		}
		command, err := commandFromRow(row)
		if err != nil {
			return err
		}
		if command.Status != devices.CommandStatusRequested && command.Status != devices.CommandStatusAccepted {
			if devices.MatchesCommandCompletion(command, completion) {
				return nil
			}
			return devices.ErrCommandTerminal
		}
		rows, err := transaction.queries.CompleteCommand(ctx, dbsqlc.CompleteCommandParams{
			Status:      string(completion.Status),
			CompletedAt: sql.NullString{String: formatTime(completion.CompletedAt), Valid: true},
			FailureCode: nullableCompletionFailure(completion.FailureCode),
			ID:          string(completion.ID),
		})
		if err != nil {
			return fmt.Errorf("complete command: %w", err)
		}
		if rows != 1 {
			return devices.ErrCommandTerminal
		}
		completedAt := completion.CompletedAt
		command.Status = completion.Status
		command.CompletedAt = &completedAt
		command.FailureCode = nil
		if completion.FailureCode != "" {
			failureCode := completion.FailureCode
			command.FailureCode = &failureCode
		}
		transaction.report(devices.CopyCommandRecord(command))
		return nil
	})
}

func (repository *DeviceRepository) InterruptActiveCommands(ctx context.Context, completedAt time.Time) error {
	return repository.transaction(ctx, "active command interruption", func(transaction *commandTransaction) error {
		rows, err := transaction.queries.InterruptActiveCommands(
			ctx, dbsqlc.InterruptActiveCommandsParams{
				CompletedAt: sql.NullString{String: formatTime(completedAt), Valid: true},
			},
		)
		if err != nil {
			return fmt.Errorf("interrupt active commands: %w", err)
		}
		for _, row := range rows {
			command, mapErr := commandFromRow(row)
			if mapErr != nil {
				// Reporting is best-effort: a corrupt retained row must not roll
				// back the interruption or block startup.
				transaction.skip(row.ID)
				continue
			}
			transaction.report(command)
		}
		return nil
	})
}
