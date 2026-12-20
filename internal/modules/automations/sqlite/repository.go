// Package sqlite implements the automations persistence seams over one migrated
// SQLite database: transaction boundaries, query execution, generated dbsqlc row
// types, row mapping, and the query sources under dbqueries. It imports the
// automations domain, never the reverse.
//
// Transactions never call devices, NATS, or workers.
package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/automations/sqlite/dbsqlc"
	"github.com/mholtzscher/hearth/internal/process/telemetry"
)

// Compile-time proof that one repository satisfies the complete persistence seam
// and its narrower definition-management capability.
var (
	_ automations.Repository           = (*AutomationRepository)(nil)
	_ automations.DefinitionRepository = (*AutomationRepository)(nil)
)

// AutomationRepository persists automation definitions, admission, execution, and
// history. Run and Skip identities are minted inside their admission transaction.
type AutomationRepository struct {
	enabledMu       sync.RWMutex
	enabledCache    *enabledAutomationsCache
	enabledVersion  uint64
	database        *sql.DB
	queries         *dbsqlc.Queries
	now             func() time.Time
	newAutomationID func() (automations.AutomationID, error)
	newRunID        func() (automations.RunID, error)
	newSkipID       func() (automations.SkipID, error)
	completed       automations.RunCompleted
}

// NewAutomationRepository uses a migrated Core database. completed reports
// every Run this repository finalizes, after its transaction commits.
func NewAutomationRepository(
	database *sql.DB,
	dependencies automations.Dependencies,
	completed automations.RunCompleted,
) *AutomationRepository {
	if completed == nil {
		panic("automations: RunCompleted hook is required")
	}
	dependencies = dependencies.WithDefaults()
	return &AutomationRepository{
		database:        database,
		queries:         dbsqlc.New(database),
		now:             dependencies.Now,
		newAutomationID: dependencies.NewAutomationID,
		newRunID:        dependencies.NewRunID,
		newSkipID:       dependencies.NewSkipID,
		completed:       completed,
	}
}

// transactionRollbackError retains the action failure for private diagnosis while
// only cleanup participates in classification. An expected action error must not
// disguise a failed rollback as an ordinary client conflict or cancellation.
type transactionRollbackError struct {
	primary  error
	rollback error
}

func (*transactionRollbackError) Error() string { return "automation transaction rollback failed" }

func (err *transactionRollbackError) Cause() error { return err.primary }

func (err *transactionRollbackError) Unwrap() error { return err.rollback }

// runCollector holds the Runs one transaction finalized. They are reported
// only after Commit succeeds, so a rollback or a no-op write reports nothing.
type runCollector struct {
	telemetry.Changed[automations.Run]

	definitionsChanged bool
}

// transaction is the single transaction owner, committing only when the action
// returns nil and then reporting each Run the action finalized.
func (repo *AutomationRepository) transaction(
	ctx context.Context,
	action func(*dbsqlc.Queries, *runCollector) error,
) error {
	transaction, err := repo.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("automation transaction begin: %w", err)
	}
	defer func() { _ = transaction.Rollback() }()
	collector := &runCollector{}
	if err = action(repo.queries.WithTx(transaction), collector); err != nil {
		if rollbackErr := transaction.Rollback(); rollbackErr != nil {
			return &transactionRollbackError{primary: err, rollback: rollbackErr}
		}
		return err
	}
	// A new admission can acquire SQLite's connection as soon as Commit
	// releases it. Keep it from seeing the previous snapshot in that gap.
	if collector.definitionsChanged {
		repo.enabledMu.Lock()
		defer repo.enabledMu.Unlock()
		// A commit error can leave the transaction outcome uncertain.
		defer repo.invalidateEnabledCache()
	}
	if err = transaction.Commit(); err != nil {
		return fmt.Errorf("automation transaction commit: %w", err)
	}
	collector.Report(ctx, "automations", repo.completed)
	return nil
}
