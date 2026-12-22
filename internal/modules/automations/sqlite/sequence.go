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
	rearming  bool
}

// While rearming, only the final predicate can release the sequence.
func (p *sequenceProgress) stage() automations.SequenceStage {
	if p.rearming {
		return p.body.Stages[len(p.body.Stages)-1]
	}
	return p.body.Stages[len(p.completed)]
}

func (p *sequenceProgress) expired(at time.Time) bool {
	return p.deadline != nil && !at.Before(*p.deadline)
}

// Cleanup may run after the first eligible report was emitted.
func (p *sequenceProgress) resetIfExpired(at time.Time) bool {
	if !p.expired(at) {
		return false
	}
	p.reset(*p.deadline)
	return true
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
		if p.resetIfExpired(at) {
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
	matched, err := automations.MatchSequenceStage(p.stage(), fact.Value)
	if err != nil {
		return err
	}
	if p.rearming {
		if matched || !fact.EmittedAt.After(p.activated) {
			return p.save(ctx, queries)
		}
		p.rearming = false
		if p.stage().EntityID != fact.EntityID {
			// Receive order is global across Entities. Keep this cursor and
			// require a first-stage report emitted after release.
			p.activated = admittedAt.UTC()
			return p.save(ctx, queries)
		}
		// A clearing report may itself start the first stage.
		matched, err = automations.MatchSequenceStage(p.stage(), fact.Value)
		if err != nil {
			return err
		}
	}
	if err = p.applyReport(fact.EmittedAt.UTC(), admittedAt, startupAt, matched); err != nil {
		return err
	}
	return p.save(ctx, queries)
}

func (p *sequenceProgress) applyReport(start, admittedAt, startupAt time.Time, matched bool) error {
	if !matched {
		p.started, p.due = nil, nil
	} else if p.started == nil && start.After(p.activated) && start.After(startupAt) &&
		admittedAt.Sub(start) <= automations.FactMaximumAge {
		duration, durationErr := automations.SequenceDuration(p.stage().ForSeconds)
		if durationErr != nil {
			return durationErr
		}
		p.started, p.due = &start, new(start.Add(duration))
	}
	return nil
}
