package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/mholtzscher/hearth/internal/modules/devices"
	"github.com/mholtzscher/hearth/internal/modules/devices/sqlite/dbsqlc"
)

func (repository *DeviceRepository) ListDevices(
	ctx context.Context,
	params devices.ListDevicesParams,
) (devices.Page[devices.Device], error) {
	if !devices.ValidPageLimit(params.Limit) {
		return devices.Page[devices.Device]{}, devices.ErrInvalidPage
	}
	afterID := ""
	if params.AfterID != nil {
		afterID = string(*params.AfterID)
	}
	tx, err := repository.readDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return devices.Page[devices.Device]{}, fmt.Errorf("begin list devices: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	queries := repository.readQueries.WithTx(tx)
	rows, err := queries.ListDevices(ctx, dbsqlc.ListDevicesParams{
		ID: afterID, Limit: int64(params.Limit + 1),
	})
	if err != nil {
		return devices.Page[devices.Device]{}, fmt.Errorf("list devices: %w", err)
	}
	items := make([]devices.Device, len(rows))
	for index, row := range rows {
		items[index] = deviceFromRow(dbsqlc.GetDeviceRow(row))
	}
	page := pageFromExtra(items, params.Limit)
	if err = attachDeviceLabels(ctx, queries, page.Items); err != nil {
		return devices.Page[devices.Device]{}, err
	}
	return page, nil
}

func (repository *DeviceRepository) GetDevice(
	ctx context.Context,
	params devices.GetDeviceParams,
) (devices.DeviceAggregate, error) {
	if !devices.ValidPageLimit(params.EntityLimit) {
		return devices.DeviceAggregate{}, devices.ErrInvalidPage
	}
	tx, err := repository.readDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return devices.DeviceAggregate{}, fmt.Errorf("begin get device: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	queries := repository.readQueries.WithTx(tx)
	row, err := queries.GetDevice(ctx, dbsqlc.GetDeviceParams{ID: string(params.ID)})
	if errors.Is(err, sql.ErrNoRows) {
		return devices.DeviceAggregate{}, devices.ErrDeviceNotFound
	}
	if err != nil {
		return devices.DeviceAggregate{}, fmt.Errorf("get device: %w", err)
	}
	deviceID := params.ID
	entities, err := repository.listEntitiesTx(ctx, tx, devices.ListEntitiesParams{
		DeviceID: &deviceID, AfterID: params.AfterEntityID, Limit: params.EntityLimit,
	})
	if err != nil {
		return devices.DeviceAggregate{}, err
	}
	device, err := withDeviceLabels(ctx, queries, deviceFromRow(row))
	if err != nil {
		return devices.DeviceAggregate{}, err
	}
	return devices.DeviceAggregate{
		Device:   device,
		Entities: entities,
	}, nil
}

func (repository *DeviceRepository) ListEntities(
	ctx context.Context,
	params devices.ListEntitiesParams,
) (devices.Page[devices.EntityWithState], error) {
	if !devices.ValidPageLimit(params.Limit) {
		return devices.Page[devices.EntityWithState]{}, devices.ErrInvalidPage
	}
	selector, err := devices.PrepareEntitySelector(repository.catalog, params.Selector)
	if err != nil {
		return devices.Page[devices.EntityWithState]{}, err
	}
	params.Selector = selector
	// Keep the page and its effective labels on the same SQLite snapshot.
	tx, err := repository.readDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return devices.Page[devices.EntityWithState]{}, fmt.Errorf("begin list entities: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	return repository.listEntitiesTx(ctx, tx, params)
}

func (repository *DeviceRepository) listEntitiesTx(
	ctx context.Context,
	tx *sql.Tx,
	params devices.ListEntitiesParams,
) (devices.Page[devices.EntityWithState], error) {
	afterID := ""
	if params.AfterID != nil {
		afterID = string(*params.AfterID)
	}
	queries := repository.readQueries.WithTx(tx)
	var rows []dbsqlc.EntityReadProjection
	var err error
	switch {
	case !params.Selector.IsZero():
		rows, err = listEntitiesBySelector(ctx, tx, queries, params, afterID)
	case params.DeviceID != nil:
		rows, err = queries.ListEntitiesByDevice(ctx, dbsqlc.ListEntitiesByDeviceParams{
			DeviceID: string(*params.DeviceID), ID: afterID, Limit: int64(params.Limit + 1),
		})
		if err != nil {
			err = fmt.Errorf("list entities by device: %w", err)
		}
	default:
		rows, err = queries.ListEntities(ctx, dbsqlc.ListEntitiesParams{
			ID: afterID, Limit: int64(params.Limit + 1),
		})
		if err != nil {
			err = fmt.Errorf("list entities: %w", err)
		}
	}
	if err != nil {
		return devices.Page[devices.EntityWithState]{}, err
	}
	page, err := entityPageFromRows(rows, params.Limit)
	if err != nil {
		return devices.Page[devices.EntityWithState]{}, err
	}
	if err = attachEntityLabels(ctx, queries, page.Items); err != nil {
		return devices.Page[devices.EntityWithState]{}, err
	}
	return page, nil
}

func (repository *DeviceRepository) ListEntityCommands(
	ctx context.Context,
	params devices.ListEntityCommandsParams,
) (devices.Page[devices.CommandRecord], error) {
	if !devices.ValidPageLimit(params.Limit) || (params.BeforeRequestedAt == nil) != (params.BeforeID == nil) {
		return devices.Page[devices.CommandRecord]{}, devices.ErrInvalidPage
	}
	queries := repository.readQueries
	var rows []dbsqlc.Command
	var err error
	if params.BeforeRequestedAt == nil {
		rows, err = queries.ListEntityCommandsFirstPage(ctx, dbsqlc.ListEntityCommandsFirstPageParams{
			EntityID: string(params.EntityID), Limit: int64(params.Limit + 1),
		})
	} else {
		requestedAt := formatSortableTime(*params.BeforeRequestedAt)
		rows, err = queries.ListEntityCommandsAfter(ctx, dbsqlc.ListEntityCommandsAfterParams{
			EntityID: string(params.EntityID), RequestedAt: requestedAt, RequestedAt_2: requestedAt,
			ID: string(*params.BeforeID), Limit: int64(params.Limit + 1),
		})
	}
	if err != nil {
		return devices.Page[devices.CommandRecord]{}, fmt.Errorf("list entity commands: %w", err)
	}
	items := make([]devices.CommandRecord, 0, len(rows))
	for _, row := range rows {
		command, mappingErr := commandFromRow(row)
		if mappingErr != nil {
			return devices.Page[devices.CommandRecord]{}, fmt.Errorf("map entity command: %w", mappingErr)
		}
		items = append(items, command)
	}
	return pageFromExtra(items, params.Limit), nil
}

func (repository *DeviceRepository) ListCommands(
	ctx context.Context,
	params devices.ListCommandsParams,
) (devices.Page[devices.CommandRecord], error) {
	if !devices.ValidPageLimit(params.Limit) || (params.BeforeRequestedAt == nil) != (params.BeforeID == nil) {
		return devices.Page[devices.CommandRecord]{}, devices.ErrInvalidPage
	}
	queries := repository.readQueries
	limit := int64(params.Limit + 1)
	var rows []dbsqlc.Command
	var err error
	entityID := ""
	if params.EntityID != nil {
		entityID = string(*params.EntityID)
	}
	status := ""
	if params.Status != nil {
		status = string(*params.Status)
	}
	if params.BeforeRequestedAt == nil {
		switch {
		case entityID != "" && status != "":
			rows, err = queries.ListCommandsByEntityStatusFirstPage(
				ctx,
				dbsqlc.ListCommandsByEntityStatusFirstPageParams{
					EntityID: entityID, Status: status, Limit: limit,
				},
			)
		case entityID != "":
			rows, err = queries.ListCommandsByEntityFirstPage(ctx, dbsqlc.ListCommandsByEntityFirstPageParams{
				EntityID: entityID, Limit: limit,
			})
		case status != "":
			rows, err = queries.ListCommandsByStatusFirstPage(ctx, dbsqlc.ListCommandsByStatusFirstPageParams{
				Status: status, Limit: limit,
			})
		default:
			rows, err = queries.ListCommandsFirstPage(ctx, dbsqlc.ListCommandsFirstPageParams{Limit: limit})
		}
	} else {
		requestedAt := formatSortableTime(*params.BeforeRequestedAt)
		beforeID := string(*params.BeforeID)
		switch {
		case entityID != "" && status != "":
			rows, err = queries.ListCommandsByEntityStatusAfter(ctx, dbsqlc.ListCommandsByEntityStatusAfterParams{
				EntityID: entityID, Status: status,
				RequestedAt: requestedAt, RequestedAt_2: requestedAt, ID: beforeID, Limit: limit,
			})
		case entityID != "":
			rows, err = queries.ListCommandsByEntityAfter(ctx, dbsqlc.ListCommandsByEntityAfterParams{
				EntityID:    entityID,
				RequestedAt: requestedAt, RequestedAt_2: requestedAt, ID: beforeID, Limit: limit,
			})
		case status != "":
			rows, err = queries.ListCommandsByStatusAfter(ctx, dbsqlc.ListCommandsByStatusAfterParams{
				Status:      status,
				RequestedAt: requestedAt, RequestedAt_2: requestedAt, ID: beforeID, Limit: limit,
			})
		default:
			rows, err = queries.ListCommandsAfter(ctx, dbsqlc.ListCommandsAfterParams{
				RequestedAt: requestedAt, RequestedAt_2: requestedAt, ID: beforeID, Limit: limit,
			})
		}
	}
	if err != nil {
		return devices.Page[devices.CommandRecord]{}, fmt.Errorf("list commands: %w", err)
	}
	items := make([]devices.CommandRecord, 0, len(rows))
	for _, row := range rows {
		command, mappingErr := commandFromRow(row)
		if mappingErr != nil {
			return devices.Page[devices.CommandRecord]{}, fmt.Errorf("map command: %w", mappingErr)
		}
		items = append(items, command)
	}
	return pageFromExtra(items, params.Limit), nil
}

func pageFromExtra[T any](items []T, limit int) devices.Page[T] {
	hasMore := len(items) > limit
	if hasMore {
		items = items[:limit]
	}
	if items == nil {
		items = make([]T, 0)
	}
	return devices.Page[T]{Items: items, HasMore: hasMore}
}

func (repository *DeviceRepository) GetEntity(
	ctx context.Context,
	id devices.EntityID,
) (devices.EntityWithState, error) {
	tx, err := repository.readDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return devices.EntityWithState{}, fmt.Errorf("begin get entity: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	queries := repository.readQueries.WithTx(tx)
	row, err := queries.GetEntity(ctx, dbsqlc.GetEntityParams{ID: string(id)})
	if errors.Is(err, sql.ErrNoRows) {
		return devices.EntityWithState{}, devices.ErrEntityNotFound
	}
	if err != nil {
		return devices.EntityWithState{}, fmt.Errorf("get entity: %w", err)
	}
	view, err := entityWithStateFromRow(row)
	if err != nil {
		return devices.EntityWithState{}, err
	}
	return withEntityLabels(ctx, queries, view)
}
