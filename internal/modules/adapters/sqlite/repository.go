// Package sqlite persists Adapter runtime, health, publication, and Function evidence.
package sqlite

import (
	"context"
	"database/sql"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	"github.com/mholtzscher/hearth/internal/modules/adapters/sqlite/dbsqlc"
	"github.com/mholtzscher/hearth/internal/process/telemetry"
)

var (
	_ adapters.RuntimeRepository      = (*AdapterRepository)(nil)
	_ adapters.RetirementRepository   = (*AdapterRepository)(nil)
	_ adapters.ReadRepository         = (*AdapterRepository)(nil)
	_ adapters.HealthPublicationStore = (*AdapterRepository)(nil)
	_ adapters.FunctionRepository     = (*AdapterRepository)(nil)
)

type AdapterRepository struct {
	database  *sql.DB
	queries   *dbsqlc.Queries
	completed adapters.InvocationCompleted
}

// NewAdapterRepository builds the Adapter store. The completion hook is required
// because this repository also owns Function invocation commits; callers that
// do not observe them pass adapters.DiscardInvocationCompleted.
func NewAdapterRepository(database *sql.DB, completed adapters.InvocationCompleted) *AdapterRepository {
	if completed == nil {
		panic("adapters: InvocationCompleted hook is required")
	}
	return &AdapterRepository{
		database: database, queries: dbsqlc.New(database), completed: completed,
	}
}

func AdapterStores(repository *AdapterRepository) adapters.Stores {
	return adapters.Stores{Runtimes: repository, Retirement: repository, Reads: repository}
}

// functionCompletions collects terminal Invocations written inside one
// transaction so they are reported only after Commit succeeds.
type functionCompletions = telemetry.Changed[adapters.Invocation]

func (repository *AdapterRepository) functionTransaction(
	ctx context.Context,
	work func(*dbsqlc.Queries, *functionCompletions) error,
) error {
	tx, err := repository.database.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	completions := &functionCompletions{}
	if err = work(repository.queries.WithTx(tx), completions); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	completions.Report(ctx, "adapters", repository.completed)
	return nil
}
