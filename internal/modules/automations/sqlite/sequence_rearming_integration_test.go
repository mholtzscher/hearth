//go:build integration

package sqlite_test

import (
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

func TestSequenceDifferentEntitiesRequireNewReportAfterRelease(t *testing.T) {
	t.Parallel()
	first, last := newEntityID(t), newEntityID(t)
	body := dryerTrigger(first)
	body.Stages[1].EntityID = last
	f := newSequenceFixture(t, body, nil)
	f.report(t, first, sequenceTime(0), "true")
	f.tick(t, sequenceTime(15), 1, false)
	f.report(t, last, sequenceTime(16), "false")
	if result := f.tick(t, sequenceTime(76), 1, true); len(result.StartedRuns) != 1 {
		t.Fatalf("first cycle: %+v", result.Outcome)
	}
	f.waitingForRelease(t)
	f.reopen(t, sequenceTime(77))
	f.waitingForRelease(t)
	f.report(t, first, sequenceTime(78), "false")
	early := f.seed(t, first, sequenceTime(79), "true")
	f.deliver(t, early, sequenceTime(79))
	f.report(t, last, sequenceTime(80), "false")
	f.waitingForRelease(t)
	f.report(t, last, sequenceTime(81), "true")
	f.status(t, 1, nil, nil)
	f.deliver(t, early, sequenceTime(82))
	f.status(t, 1, nil, nil)
	f.report(t, first, sequenceTime(83), "true")
	f.status(t, 1, new(sequenceTime(98)), nil)
	f.tick(t, sequenceTime(98), 1, false)
	f.report(t, last, sequenceTime(99), "false")
	result := f.tick(t, sequenceTime(159), 1, true)
	if len(result.Skips) != 1 || result.Skips[0].Reason != automations.SkipBusy {
		t.Fatalf("second cycle: %+v", result.Outcome)
	}
	f.waitingForRelease(t)
}

func TestSequenceSameEntityClearingReportStartsNextCycleOnlyWhenFresh(t *testing.T) {
	t.Parallel()
	entity := newEntityID(t)
	f := newSequenceFixture(t, dryerTrigger(entity), nil)
	f.report(t, entity, sequenceTime(0), "true")
	f.tick(t, sequenceTime(15), 1, false)
	f.report(t, entity, sequenceTime(16), "false")
	f.tick(t, sequenceTime(76), 1, true)
	f.waitingForRelease(t)
	f.report(t, entity, sequenceTime(77), "false")
	f.waitingForRelease(t)
	clearingReport := f.seed(t, entity, sequenceTime(78), "true")
	clearingReport.Disposition = devices.DispositionUnchanged
	f.deliver(t, clearingReport, sequenceTime(79))
	f.status(t, 1, new(sequenceTime(93)), nil)
	f.tick(t, sequenceTime(93), 1, false)
	f.report(t, entity, sequenceTime(94), "false")
	result := f.tick(t, sequenceTime(154), 1, true)
	if len(result.Skips) != 1 || result.Skips[0].Reason != automations.SkipBusy {
		t.Fatalf("second cycle: %+v", result.Outcome)
	}
	f.waitingForRelease(t)
	stale := f.seed(t, entity, sequenceTime(155), "true")
	f.deliver(t, stale, sequenceTime(186))
	f.status(t, 1, nil, nil)
	f.report(t, entity, sequenceTime(187), "true")
	f.status(t, 1, new(sequenceTime(202)), nil)
}

func TestSequenceRearmingPreservesFinalStateCursorAcrossRestart(t *testing.T) {
	t.Parallel()
	entity := newEntityID(t)
	f := newSequenceFixture(t, singleStageTrigger(entity), nil)
	f.report(t, entity, sequenceTime(0), "true")
	// State has already incorporated both reports, but their Facts are delayed.
	delayed := f.seed(t, entity, sequenceTime(11), "false")
	f.seed(t, entity, sequenceTime(12), "true")
	f.tick(t, sequenceTime(10), 1, true)
	f.reopen(t, sequenceTime(13))
	f.deliver(t, delayed, sequenceTime(14))
	f.waitingForRelease(t)
	f.report(t, entity, sequenceTime(15), "true")
	f.tick(t, sequenceTime(25), 0, false)
	f.waitingForRelease(t)
	f.report(t, entity, sequenceTime(26), "false")
	f.status(t, 1, nil, nil)
	f.report(t, entity, sequenceTime(27), "true")
	f.status(t, 1, new(sequenceTime(37)), nil)
}
