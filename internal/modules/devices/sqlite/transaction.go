package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"

	"github.com/mholtzscher/hearth/internal/modules/devices"
	"github.com/mholtzscher/hearth/internal/modules/devices/sqlite/dbsqlc"
	"github.com/mholtzscher/hearth/internal/process/telemetry"
)

// commandTransaction is one devices serializable transaction. Terminal Command
// records written by its action are collected here and reported to the
// repository's CommandCompleted hook only after the transaction commits.
type commandTransaction struct {
	tx      *sql.Tx
	queries *dbsqlc.Queries
	changed telemetry.Changed[devices.CommandRecord]
}

// report records one Command row this transaction actually changed. Call it
// only after the write succeeds; a later rollback discards the record.
func (transaction *commandTransaction) report(record devices.CommandRecord) {
	transaction.changed.Add(record)
}

// skip records one changed Command row that could not be mapped into a
// completion record, so it is diagnosed only after a successful commit.
func (transaction *commandTransaction) skip(commandID string) {
	transaction.changed.Skip(telemetry.Skipped{
		Event: "command.completed",
		Attrs: []slog.Attr{slog.String("command_id", commandID)},
	})
}

// transaction is the single transaction owner for Command terminal writes. It
// commits only when the action returns nil, and reports nothing when the
// action fails, a rollback happens, or the commit fails.
func (repository *DeviceRepository) transaction(
	ctx context.Context,
	label string,
	action func(*commandTransaction) error,
) error {
	tx, err := repository.database.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return fmt.Errorf("begin %s: %w", label, err)
	}
	defer func() { _ = tx.Rollback() }()
	transaction := &commandTransaction{tx: tx, queries: repository.queries.WithTx(tx)}
	if actionErr := action(transaction); actionErr != nil {
		return actionErr
	}
	if commitErr := tx.Commit(); commitErr != nil {
		return fmt.Errorf("commit %s: %w", label, commitErr)
	}
	transaction.changed.Report(ctx, "devices", repository.completed)
	return nil
}
