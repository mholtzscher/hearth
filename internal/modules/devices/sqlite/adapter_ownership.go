package sqlite

import (
	"context"
	"fmt"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	"github.com/mholtzscher/hearth/internal/modules/devices/sqlite/dbsqlc"
)

// CountAdapterOwnership satisfies adapters.AdapterOwnershipReader for assembly.
var _ adapters.AdapterOwnershipReader = (*DeviceRepository)(nil)

func (repository *DeviceRepository) CountAdapterOwnership(ctx context.Context, adapterID string) (int, int, error) {
	row, err := repository.queries.CountAdapterOwnership(ctx, dbsqlc.CountAdapterOwnershipParams{AdapterID: adapterID})
	if err != nil {
		return 0, 0, fmt.Errorf("count Adapter ownership: %w", err)
	}
	return int(row.BindingCount), int(row.MappingCount), nil
}
