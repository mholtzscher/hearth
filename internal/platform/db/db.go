package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"strings"

	"github.com/XSAM/otelsql"
	"github.com/pressly/goose/v3"
	"go.opentelemetry.io/otel/attribute"
	_ "modernc.org/sqlite" // Register the SQLite database/sql driver.
)

// Open opens the core SQLite database with the required connection policy.
func Open(ctx context.Context, path string) (*sql.DB, error) {
	const options = "_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"
	return openPool(ctx, path, options, 1, attribute.String("hearth.sqlite.pool", "write"))
}

const readOnlyMaxOpenConns = 4

// IsInMemoryPath reports whether SQLite uses an in-memory database.
func IsInMemoryPath(path string) bool {
	name, query, _ := strings.Cut(strings.TrimSpace(path), "?")
	if name == ":memory:" || strings.HasPrefix(name, "file::memory:") {
		return true
	}
	params, _ := url.ParseQuery(query)
	return params.Get("mode") == "memory"
}

// OpenReadOnly opens a reader pool after Open has enabled WAL on the file.
func OpenReadOnly(ctx context.Context, path string) (*sql.DB, error) {
	if IsInMemoryPath(path) {
		return nil, errors.New("read-only SQLite pool requires a file-backed database")
	}
	if strings.TrimSpace(path) != "" && !strings.HasPrefix(path, "file:") {
		name, query, hasQuery := strings.Cut(path, "?")
		path = "file:" + (&url.URL{Path: name}).EscapedPath()
		if hasQuery {
			path += "?" + query
		}
	}
	const options = "mode=ro&_pragma=query_only(1)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
	return openPool(ctx, path, options, readOnlyMaxOpenConns, attribute.String("hearth.sqlite.pool", "read"))
}

func openPool(ctx context.Context, path, options string, size int, attrs ...attribute.KeyValue) (*sql.DB, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("SQLite path is required")
	}
	separator := "?"
	if strings.Contains(path, "?") {
		separator = "&"
	}
	dsn := path + separator + options
	database, err := openTraced(dsn)
	if err != nil {
		return nil, fmt.Errorf("open SQLite: %w", err)
	}
	database.SetMaxOpenConns(size)
	database.SetMaxIdleConns(size)
	attrs = append(attrs, attribute.String("db.system.name", "sqlite"))
	if _, metricsErr := otelsql.RegisterDBStatsMetrics(database,
		otelsql.WithAttributes(attrs...)); metricsErr != nil {
		_ = database.Close()
		return nil, fmt.Errorf("register SQLite metrics: %w", metricsErr)
	}
	if pingErr := database.PingContext(ctx); pingErr != nil {
		_ = database.Close()
		return nil, fmt.Errorf("ping SQLite: %w", pingErr)
	}
	return database, nil
}

// Migrate applies all embedded Goose migrations.
func Migrate(ctx context.Context, database *sql.DB) error {
	provider, err := NewMigrationProvider(database)
	if err != nil {
		return fmt.Errorf("create migration provider: %w", err)
	}
	if _, migrationErr := provider.Up(ctx); migrationErr != nil {
		return fmt.Errorf("apply migrations: %w", migrationErr)
	}
	return nil
}

// NewMigrationProvider constructs the Core migration set, including the
// transactional data migrations.
func NewMigrationProvider(database *sql.DB) (*goose.Provider, error) {
	migrations, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		return nil, fmt.Errorf("open embedded migrations: %w", err)
	}
	return goose.NewProvider(
		goose.DialectSQLite3,
		database,
		migrations,
		goose.WithExcludeNames(
			[]string{
				"00023_automation_expressions.sql",
				"00024_automation_value_contract.sql",
				"00030_observation_rollups.sql",
				"00031_state_changes.sql",
			},
		),
		goose.WithGoMigrations(
			goose.NewGoMigration(
				particulateMatterUnitMigrationVersion,
				&goose.GoFunc{RunTx: migrateParticulateMatterUnit},
				&goose.GoFunc{RunTx: refuseParticulateMatterUnitDown},
			),
			goose.NewGoMigration(
				forecastNeutralMigrationVersion,
				&goose.GoFunc{RunTx: migrateForecastNeutral},
				&goose.GoFunc{RunTx: refuseForecastNeutralDown},
			),
			goose.NewGoMigration(
				observationRollupsMigrationVersion,
				&goose.GoFunc{RunTx: migrateObservationRollups},
				&goose.GoFunc{RunTx: reverseObservationRollups},
			),
			goose.NewGoMigration(
				stateChangesMigrationVersion,
				&goose.GoFunc{RunTx: migrateStateChanges},
				&goose.GoFunc{RunTx: reverseStateChanges},
			),
			goose.NewGoMigration(automationExpressionsMigrationVersion,
				&goose.GoFunc{RunTx: migrateAutomationExpressions},
				&goose.GoFunc{RunTx: refuseAutomationExpressionsDown}),
			goose.NewGoMigration(
				automationValueContractMigrationVersion,
				&goose.GoFunc{RunTx: migrateAutomationValueContract},
				&goose.GoFunc{RunTx: refuseAutomationValueContractDown},
			),
		),
	)
}
