package sqlite

import (
	"context"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/automations/sqlite/dbsqlc"
)

func loadSequenceStatuses(
	ctx context.Context, queries *dbsqlc.Queries, record *automations.Record, at time.Time,
) error {
	positions, err := loadSequenceProgress(ctx, queries, *record)
	if err != nil {
		return err
	}
	for _, p := range positions {
		if p.expired(at) {
			p.reset(at)
		}
		record.SequenceStatuses = append(record.SequenceStatuses, automations.SequenceStatus{
			TriggerID: automations.TriggerID(p.key.TriggerID), Stage: len(p.completed) + 1,
			DueAt: p.due, Deadline: p.deadline,
		})
	}
	return nil
}
