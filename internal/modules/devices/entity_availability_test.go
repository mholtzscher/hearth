package devices //nolint:testpackage // Tests exercise package-private lease-expiry state.

import (
	"context"
	"errors"
	"testing"
	"time"
)

const testAvailabilityRequestID = "avl_01890f47-7a6b-7c4d-8e9f-0123456789ab"

type availabilityServiceRepository struct {
	write   AvailabilityBatchWrite
	receipt time.Time
	calls   int
}

func (repository *availabilityServiceRepository) ReportEntityAvailability(
	_ context.Context,
	write AvailabilityBatchWrite,
) (time.Time, error) {
	repository.calls++
	repository.write = write
	return repository.receipt, nil
}

func TestReportEntityAvailabilityAllowsReadinessPauseAndOwnsInput(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 8, 29, 15, 0, 0, 0, time.UTC)
	entityID, err := ParseEntityID("ent_01890f47-7a6b-7c4d-8e9f-0123456789ab")
	if err != nil {
		t.Fatal(err)
	}
	source := now.Add(-2 * time.Minute)
	receipt := now.Add(-time.Minute) // A retry returns the original report time.
	repository := &availabilityServiceRepository{receipt: receipt}
	service := newTestService(repository, nil, nil, Dependencies{Now: func() time.Time { return now }})
	reports := []EntityAvailabilityReport{{
		EntityID: entityID, Status: EntityAvailabilityUnavailable,
		SourceObservedAt: source.In(time.FixedZone("offset", 2*60*60)),
		Reason:           &HealthReason{Code: "adapter.some-other-software.entity_unavailable"},
	}}

	reportedAt, err := service.ReportEntityAvailability(
		context.Background(), testAvailabilityRequestID, "simulator", testRuntimeID, reports,
	)
	if err != nil {
		t.Fatal(err)
	}
	if !reportedAt.Equal(receipt) || repository.calls != 1 ||
		repository.write.RequestID != testAvailabilityRequestID ||
		repository.write.AdapterID != "simulator" || repository.write.RuntimeID != testRuntimeID ||
		!repository.write.ReportedAt.Equal(now) ||
		len(repository.write.Reports) != 1 {
		t.Fatalf("availability write = %#v, reported at %v", repository.write, reportedAt)
	}

	report := repository.write.Reports[0]
	if report.EntityID != entityID || report.Status != EntityAvailabilityUnavailable ||
		!report.SourceObservedAt.Equal(source) || report.SourceObservedAt.Location() != time.UTC {
		t.Fatalf("forwarded report = %#v", report)
	}
	reports[0].Reason.Code = "hearth.changed"
	if repository.write.Reports[0].Reason.Code != "adapter.some-other-software.entity_unavailable" {
		t.Fatal("repository availability write aliases caller input")
	}
}

func TestReportEntityAvailabilityRejectsMalformedBatchesBeforePersistence(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 8, 29, 15, 0, 0, 0, time.UTC)
	entityID, err := ParseEntityID("ent_01890f47-7a6b-7c4d-8e9f-0123456789ab")
	if err != nil {
		t.Fatal(err)
	}
	valid := EntityAvailabilityReport{
		EntityID: entityID, Status: EntityAvailabilityAvailable, SourceObservedAt: now,
	}
	for _, test := range []struct {
		name    string
		reports []EntityAvailabilityReport
	}{
		{name: "empty"},
		{name: "duplicate Entity", reports: []EntityAvailabilityReport{valid, {
			EntityID: valid.EntityID, Status: EntityAvailabilityAvailable,
			SourceObservedAt: valid.SourceObservedAt.Add(time.Second),
		}}},
		{name: "unknown status", reports: []EntityAvailabilityReport{{
			EntityID: entityID, Status: EntityAvailabilityUnknown, SourceObservedAt: now,
		}}},
		{name: "available reason", reports: []EntityAvailabilityReport{{
			EntityID: entityID, Status: EntityAvailabilityAvailable, SourceObservedAt: now,
			Reason: &HealthReason{Code: "hearth.entity_unavailable"},
		}}},
		{name: "unavailable without reason", reports: []EntityAvailabilityReport{{
			EntityID: entityID, Status: EntityAvailabilityUnavailable, SourceObservedAt: now,
		}}},
		{name: "zero source time", reports: []EntityAvailabilityReport{{
			EntityID: entityID, Status: EntityAvailabilityAvailable,
		}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			repository := &availabilityServiceRepository{}
			service := newTestService(repository, nil, nil, Dependencies{Now: func() time.Time { return now }})
			if _, reportErr := service.ReportEntityAvailability(
				context.Background(), testAvailabilityRequestID, "simulator", testRuntimeID, test.reports,
			); !errors.Is(reportErr, ErrInvalidAvailabilityRequest) {
				t.Fatalf("malformed availability batch error = %v", reportErr)
			}
			if repository.calls != 0 {
				t.Fatalf("repository calls = %d, want 0", repository.calls)
			}
		})
	}
}
