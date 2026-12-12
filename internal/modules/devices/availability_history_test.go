package devices //nolint:testpackage // Tests exercise availability history ownership.
import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestServiceAvailabilityHistoryReturnsOwnedCopiesAndValidatesPages(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	now := time.Date(2026, 8, 29, 13, 0, 0, 0, time.UTC)
	sourceObservedAt := now.Add(-time.Second)
	repository := &availabilityHistoryRepositoryStub{}
	repository.availabilityHistoryPage = Page[HealthTransition]{Items: []HealthTransition{{
		ReceiveOrder: 5, Status: string(EntityAvailabilityUnavailable), Source: "adapter_health",
		Reason:           &HealthReason{Code: "hearth.network_unreachable"},
		SourceObservedAt: new(sourceObservedAt), ObservedAt: now,
	}}, HasMore: true}
	service := newTestService(repository, nil, nil, Dependencies{})
	availabilityHistory, err := service.ListEntityAvailabilityHistory(
		ctx,
		ListEntityAvailabilityParams{EntityID: commandTestEntityID, Limit: 10},
	)
	if err != nil || !availabilityHistory.HasMore || len(availabilityHistory.Items) != 1 {
		t.Fatalf("availability history = %#v, %v", availabilityHistory, err)
	}
	availabilityHistory.Items[0].Reason.Code = "changed"
	*availabilityHistory.Items[0].SourceObservedAt = time.Time{}
	stored := repository.availabilityHistoryPage.Items[0]
	if stored.Reason.Code != "hearth.network_unreachable" || !stored.SourceObservedAt.Equal(sourceObservedAt) {
		t.Fatal("availability history result aliases repository data")
	}
	for _, params := range []ListEntityAvailabilityParams{
		{EntityID: "invalid", Limit: 10},
		{EntityID: commandTestEntityID, Limit: 0},
		{EntityID: commandTestEntityID, Limit: 201},
		{EntityID: commandTestEntityID, Limit: 10, BeforeReceiveOrder: new(int64(0))},
	} {
		_, invalidErr := service.ListEntityAvailabilityHistory(ctx, params)
		if !errors.Is(invalidErr, ErrInvalidPage) || repository.availabilityHistoryCalls != 1 {
			t.Fatalf("params = %+v, error = %v, calls = %d", params, invalidErr, repository.availabilityHistoryCalls)
		}
	}
}
