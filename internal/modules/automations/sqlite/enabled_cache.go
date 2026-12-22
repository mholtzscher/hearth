package sqlite

import (
	"context"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/automations/sqlite/dbsqlc"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// enabledAutomationsCache is immutable after publication. Both views retain
// the query's Automation ID order.
type enabledAutomationsCache struct {
	records  []automations.Record
	byEntity map[devices.EntityID][]automations.Record
}

// loadEnabledSnapshot never waits for a database connection under enabledMu:
// a transaction holding that connection may itself need the cache.
func (repo *AutomationRepository) loadEnabledSnapshot(
	ctx context.Context,
	queries *dbsqlc.Queries,
) (*enabledAutomationsCache, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	repo.enabledMu.RLock()
	snap, version := repo.enabledCache, repo.enabledVersion
	repo.enabledMu.RUnlock()
	if snap != nil {
		return snap, nil
	}
	rows, err := queries.ListEnabledAutomations(ctx)
	if err != nil {
		return nil, err
	}
	snap = &enabledAutomationsCache{
		records:  make([]automations.Record, 0, len(rows)),
		byEntity: make(map[devices.EntityID][]automations.Record),
	}
	for _, row := range rows {
		record, recordErr := automationRecordFromRow(row)
		if recordErr != nil {
			return nil, recordErr
		}
		snap.records = append(snap.records, record)
		for _, trigger := range record.Definition.Triggers {
			if sequence, ok := trigger.Body.(automations.SequenceTrigger); ok {
				for _, stage := range sequence.Stages {
					snap.indexEntity(record, stage.EntityID)
				}
				continue
			}
			snap.indexEntity(record, trigger.EntityID())
		}
	}
	repo.enabledMu.Lock()
	defer repo.enabledMu.Unlock()
	// An overlapping definition commit must win over an older in-flight read.
	if repo.enabledVersion == version && repo.enabledCache == nil {
		repo.enabledCache = snap
	}
	return snap, nil
}

// invalidateEnabledCache runs under enabledMu immediately after a definition commit.
func (repo *AutomationRepository) invalidateEnabledCache() {
	repo.enabledVersion++
	repo.enabledCache = nil
}

func (snap *enabledAutomationsCache) indexEntity(record automations.Record, id devices.EntityID) {
	matches := snap.byEntity[id]
	// All Triggers and stages for one record are processed together.
	if id == "" || (len(matches) > 0 && matches[len(matches)-1].ID == record.ID) {
		return
	}
	snap.byEntity[id] = append(matches, record)
}
