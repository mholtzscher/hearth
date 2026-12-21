package sqlite

import (
	"context"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/automations/sqlite/dbsqlc"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

type sequenceProgress struct {
	key       dbsqlc.GetAutomationSequenceParams
	body      automations.SequenceTrigger
	activated time.Time
	completed []automations.StageEvidence
	started   *time.Time
	due       *time.Time
	deadline  *time.Time
	cursor    int64
}

func (p *sequenceProgress) stage() automations.HeldStateTrigger {
	return p.body.Stages[len(p.completed)]
}

func (p *sequenceProgress) expired(at time.Time) bool {
	return p.deadline != nil && !at.Before(*p.deadline)
}

func (p *sequenceProgress) reset(at time.Time) {
	*p = sequenceProgress{key: p.key, body: p.body, activated: at.UTC()}
}

func (p *sequenceProgress) save(ctx context.Context, queries *dbsqlc.Queries) error {
	params, err := p.columns()
	if err != nil {
		return err
	}
	return queries.UpsertAutomationSequence(ctx, params)
}

// loadSequenceProgress returns one position per Trigger in definition order.
// Only stored rows override the implicit stage-one position.
func loadSequenceProgress(
	ctx context.Context, queries *dbsqlc.Queries, record automations.Record,
) ([]sequenceProgress, error) {
	var positions []sequenceProgress
	for _, trigger := range record.Definition.Triggers {
		body, ok := trigger.Body.(automations.SequenceTrigger)
		if !ok {
			continue
		}
		positions = append(positions, sequenceProgress{
			body: body, activated: record.UpdatedAt, key: dbsqlc.GetAutomationSequenceParams{
				AutomationID: string(record.ID), Revision: record.Revision, TriggerID: string(trigger.ID),
			},
		})
	}
	if len(positions) == 0 {
		return nil, nil
	}
	rows, err := queries.ListAutomationSequences(ctx, dbsqlc.ListAutomationSequencesParams{
		AutomationID: string(record.ID),
	})
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		p, decodeErr := sequenceFromRow(record, row)
		if decodeErr != nil {
			return nil, decodeErr
		}
		for i := range positions {
			if positions[i].key == p.key {
				positions[i] = p
				break
			}
		}
	}
	return positions, nil
}

func activeSequences(
	ctx context.Context, queries *dbsqlc.Queries, record automations.Record, entity devices.EntityID, at time.Time,
) ([]sequenceProgress, error) {
	positions, err := loadSequenceProgress(ctx, queries, record)
	if err != nil {
		return nil, err
	}
	active := positions[:0]
	for _, p := range positions {
		if p.expired(at) {
			p.reset(at)
			if err = p.save(ctx, queries); err != nil {
				return nil, err
			}
		}
		if p.stage().EntityID == entity {
			active = append(active, p)
		}
	}
	return active, nil
}

func (p *sequenceProgress) observe(
	ctx context.Context, queries *dbsqlc.Queries, fact *automations.ObservationFact,
	order int64, admittedAt, startupAt time.Time,
) error {
	if order <= p.cursor {
		return nil
	}
	p.cursor = order
	matched, err := automations.MatchHeldState(p.stage(), fact.Value)
	if err != nil {
		return err
	}
	// ValidateDeviceFact accepts only applied and unchanged Observations.
	start := fact.EmittedAt.UTC()
	if !matched {
		p.started, p.due = nil, nil
	} else if p.started == nil && start.After(p.activated) && start.After(startupAt) &&
		admittedAt.Sub(start) <= automations.FactMaximumAge {
		duration, durationErr := automations.HeldStateDuration(p.stage().ForSeconds)
		if durationErr != nil {
			return durationErr
		}
		p.started, p.due = &start, new(start.Add(duration))
	}
	return p.save(ctx, queries)
}
