package devices //nolint:testpackage // Tests exercise package-private domain seams and repository fixtures.

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestListEntityStateHistoryValidatesBeforeRepositoryCalls(t *testing.T) {
	t.Parallel()
	invalidEntityID := EntityID("bad")
	beforeZero := int64(0)

	for _, test := range []struct {
		name   string
		params ListEntityStateHistoryParams
	}{
		{"invalid entity", ListEntityStateHistoryParams{EntityID: invalidEntityID, Limit: 50}},
		{"limit zero", ListEntityStateHistoryParams{EntityID: commandTestEntityID, Limit: 0}},
		{"limit over maximum", ListEntityStateHistoryParams{EntityID: commandTestEntityID, Limit: 201}},
		{
			"unknown filter",
			ListEntityStateHistoryParams{EntityID: commandTestEntityID, Filter: "recent", Limit: 50},
		},
		{
			"cursor below one",
			ListEntityStateHistoryParams{
				EntityID: commandTestEntityID, Limit: 50, BeforeReceiveOrder: &beforeZero,
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			repository := newReadRepository()
			service := newTestService(repository, nil, nil, Dependencies{})
			if _, err := service.ListEntityStateHistory(context.Background(), test.params); !errors.Is(
				err,
				ErrInvalidPage,
			) {
				t.Fatalf("error = %v, want ErrInvalidPage", err)
			}
			if repository.getEntityCalls != 0 || repository.historyCalls != 0 {
				t.Fatalf("repository calls = entity %d, history %d", repository.getEntityCalls, repository.historyCalls)
			}
		})
	}
}

func TestListEntityStateHistoryDefaultsFilterAndDistinguishesUnknownParent(t *testing.T) {
	t.Parallel()
	repository := newReadRepository()
	repository.entity = EntityWithState{Entity: Entity{ID: commandTestEntityID}}
	repository.historyPage = Page[EntityStateHistoryEntry]{Items: []EntityStateHistoryEntry{}, HasMore: false}
	service := newTestService(repository, nil, nil, Dependencies{})

	page, err := service.ListEntityStateHistory(
		context.Background(),
		ListEntityStateHistoryParams{EntityID: commandTestEntityID, Limit: 50},
	)
	if err != nil {
		t.Fatal(err)
	}
	if page.Items == nil || len(page.Items) != 0 || page.HasMore {
		t.Fatalf("empty history page = %#v", page)
	}
	if repository.getEntityCalls != 1 || repository.historyCalls != 1 ||
		repository.historyParams.EntityID != commandTestEntityID ||
		repository.historyParams.Filter != EntityStateHistoryFilterUpdates ||
		repository.historyParams.Limit != 50 || repository.historyParams.BeforeReceiveOrder != nil {
		t.Fatalf("history params = %#v, entity calls = %d", repository.historyParams, repository.getEntityCalls)
	}

	repository.entityErr = ErrEntityNotFound
	before := int64(7)
	_, err = service.ListEntityStateHistory(context.Background(), ListEntityStateHistoryParams{
		EntityID: commandTestEntityID, Filter: EntityStateHistoryFilterAll,
		BeforeReceiveOrder: &before, Limit: 10,
	})
	if !errors.Is(err, ErrEntityNotFound) || repository.historyCalls != 1 {
		t.Fatalf("error = %v, history calls = %d", err, repository.historyCalls)
	}
}

func TestListEntityStateHistoryReturnsOwnedValues(t *testing.T) {
	t.Parallel()
	sourceUpdatedAt := time.Date(2026, 8, 25, 10, 0, 0, 0, time.UTC)
	observedAt := sourceUpdatedAt.Add(time.Second)
	repository := newReadRepository()
	repository.entity = EntityWithState{Entity: Entity{ID: commandTestEntityID}}
	service := newTestService(repository, nil, nil, Dependencies{})
	read := func(filter EntityStateHistoryFilter, entry EntityStateHistoryEntry) *EntityStateHistoryEntry {
		t.Helper()
		repository.historyPage = Page[EntityStateHistoryEntry]{Items: []EntityStateHistoryEntry{entry}, HasMore: true}
		page, err := service.ListEntityStateHistory(t.Context(), ListEntityStateHistoryParams{
			EntityID: commandTestEntityID, Filter: filter, Limit: 1,
		})
		if err != nil || !page.HasMore || len(page.Items) != 1 || repository.historyParams.Filter != filter {
			t.Fatalf("filter %q: history page = %#v, error = %v", filter, page, err)
		}
		return &page.Items[0]
	}

	applied := read(EntityStateHistoryFilterApplied, EntityStateHistoryEntry{
		ObservationID: "obs_01890f47-7a6b-7c4d-8e9f-0123456789a1", Value: Value(`true`),
		Disposition: DispositionApplied, SourceUpdatedAt: new(sourceUpdatedAt),
		AdapterReceivedAt: observedAt, ObservedAt: observedAt, ReceiveOrder: 3,
	})
	if string(applied.Value) != "true" || applied.Rejection != nil ||
		applied.SourceUpdatedAt == nil || !applied.SourceUpdatedAt.Equal(sourceUpdatedAt) {
		t.Fatalf("applied entry = %#v", applied)
	}
	applied.Value[0] = 'f'
	applied.Rejection = new(RejectionInvalidValue)
	*applied.SourceUpdatedAt = time.Time{}
	stored := repository.historyPage.Items[0]
	if string(stored.Value) != "true" || stored.Rejection != nil || !stored.SourceUpdatedAt.Equal(sourceUpdatedAt) {
		t.Fatal("applied entry aliases repository data")
	}

	rejected := read(EntityStateHistoryFilterRejected, EntityStateHistoryEntry{
		ObservationID: "obs_01890f47-7a6b-7c4d-8e9f-0123456789a2",
		Disposition:   DispositionRejected, Rejection: new(RejectionInvalidValue),
		AdapterReceivedAt: observedAt, ObservedAt: observedAt, ReceiveOrder: 2,
	})
	if rejected.Value != nil || rejected.Rejection == nil || *rejected.Rejection != RejectionInvalidValue {
		t.Fatalf("rejected entry = %#v", rejected)
	}
	*rejected.Rejection = RejectionWrongAdapter
	if *repository.historyPage.Items[0].Rejection != RejectionInvalidValue {
		t.Fatal("rejection aliases repository data")
	}
}
