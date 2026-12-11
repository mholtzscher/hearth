package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	"github.com/mholtzscher/hearth/internal/modules/adapters/sqlite/dbsqlc"
)

// RetireAdapter marks an offline Adapter without a running Function invocation
// as retired. It deletes nothing, and a retired Adapter keeps its original time.
func (repository *AdapterRepository) RetireAdapter(
	ctx context.Context,
	write adapters.RetireAdapterWrite,
) (time.Time, error) {
	var retiredAt time.Time
	err := repository.functionTransaction(ctx, func(queries *dbsqlc.Queries, _ *functionCompletions) error {
		instance, err := queries.GetAdapterInstance(ctx, dbsqlc.GetAdapterInstanceParams{AdapterID: write.AdapterID})
		if errors.Is(err, sql.ErrNoRows) {
			return adapters.ErrAdapterNotFound
		}
		if err != nil {
			return fmt.Errorf("get Adapter for retirement: %w", err)
		}
		if instance.RetiredAt.Valid {
			retiredAt, err = parseTime(instance.RetiredAt.String)
			if err != nil {
				return fmt.Errorf("parse Adapter retired_at: %w", err)
			}
			return nil
		}
		unended, err := queries.CountUnendedAdapterRuntimes(
			ctx,
			dbsqlc.CountUnendedAdapterRuntimesParams{AdapterID: write.AdapterID},
		)
		if err != nil {
			return fmt.Errorf("count unended Adapter runtimes: %w", err)
		}
		if instance.ActiveRuntimeID.Valid || unended > 0 {
			return adapters.ErrAdapterActive
		}
		running, err := queries.CountRunningFunctionInvocations(
			ctx,
			dbsqlc.CountRunningFunctionInvocationsParams{AdapterID: write.AdapterID},
		)
		if err != nil {
			return fmt.Errorf("count running Adapter Function invocations: %w", err)
		}
		if running > 0 {
			return adapters.ErrAdapterFunctionRunning
		}
		if _, retireErr := queries.RetireAdapterInstance(ctx, dbsqlc.RetireAdapterInstanceParams{
			RetiredAt: sql.NullString{String: formatTime(write.RetiredAt), Valid: true}, AdapterID: write.AdapterID,
		}); retireErr != nil {
			return fmt.Errorf("retire Adapter: %w", retireErr)
		}
		retiredAt = write.RetiredAt
		return nil
	})
	return retiredAt, err
}
