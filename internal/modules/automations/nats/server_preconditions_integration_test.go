//go:build integration

package nats //nolint:testpackage // Exercises real admission through the private message disposition boundary.

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	automationssqlite "github.com/mholtzscher/hearth/internal/modules/automations/sqlite"
	"github.com/mholtzscher/hearth/internal/modules/devices"
	"github.com/mholtzscher/hearth/internal/platform/db/dbtest"
)

func TestDeviceFactServerTimesDoNotTerminateValidFacts(t *testing.T) {
	t.Parallel()
	t.Run("admission time", func(t *testing.T) {
		t.Parallel()
		requireDeviceFactClockRetry(t, automations.Dependencies{
			Now:                func() time.Time { return time.Time{} },
			HeldStateStartupAt: testEmittedAt(),
		})
	})
	t.Run("startup time", func(t *testing.T) {
		t.Parallel()
		first := true
		requireDeviceFactClockRetry(t, automations.Dependencies{Now: func() time.Time {
			if first {
				first = false
				return time.Time{}
			}
			return testEmittedAt()
		}})
	})
}

func requireDeviceFactClockRetry(t *testing.T, dependencies automations.Dependencies) {
	t.Helper()
	database := dbtest.OpenMigrated(t, filepath.Join(t.TempDir(), "preconditions.db"))
	repository := automationssqlite.NewAutomationRepository(
		database,
		automations.Dependencies{},
		automations.DiscardRunCompleted,
	)
	_, createErr := repository.CreateAutomation(t.Context(), automations.Definition{
		Name: "Clock retry", Enabled: true,
		Triggers: []automations.Trigger{{ID: "applied", Body: automations.ObservationTrigger{
			EntityID:     testEntityAID,
			Dispositions: []devices.ObservationDisposition{devices.DispositionApplied},
		}}},
		Steps: []automations.Step{{ID: "wait", Body: automations.DelayStep{DurationMS: 1}}},
	})
	if createErr != nil {
		t.Fatal(createErr)
	}
	validator := testValidator(t)
	wire := observationFactMessage(t, validator, defaultObservationFactInput())
	deliver := func(clocks automations.Dependencies) (int, int, []time.Duration) {
		t.Helper()
		service := automations.NewService(repository, nil, clocks)
		message := newRecordingDeviceFactMsg(wire)
		handleDeviceFactMessage(t.Context(), message, validator, service, discardLogger())
		ctx, cancel := context.WithTimeout(t.Context(), testLiveness)
		defer cancel()
		if err := service.Drain(ctx); err != nil {
			t.Fatal(err)
		}
		return message.dispositions()
	}
	acks, terms, delays := deliver(dependencies)
	if acks != 0 || terms != 0 || len(delays) != 1 || delays[0] != DeviceFactConsumerNakDelay {
		t.Errorf("server time failure: ack=%d term=%d delays=%v, want delayed Nak", acks, terms, delays)
	}
	requireReceipts := func(want int) {
		t.Helper()
		var count int
		if err := database.QueryRowContext(t.Context(), "SELECT count(*) FROM automation_fact_receipts").
			Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != want {
			t.Fatalf("Fact receipts = %d, want %d", count, want)
		}
	}
	requireReceipts(0)

	acks, terms, delays = deliver(automations.Dependencies{
		Now:                testEmittedAt,
		HeldStateStartupAt: testEmittedAt(),
	})
	if acks != 1 || terms != 0 || len(delays) != 0 {
		t.Fatalf("retry: ack=%d term=%d delays=%v, want only Ack", acks, terms, delays)
	}
	requireReceipts(1)
}
