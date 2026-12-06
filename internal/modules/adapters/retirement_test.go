package adapters //nolint:testpackage // Tests exercise package-private service fixtures.

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"
)

type ownershipReaderStub struct {
	bindings, mappings int
	err                error
	calls              []string
}

func (stub *ownershipReaderStub) CountAdapterOwnership(_ context.Context, adapterID string) (int, int, error) {
	stub.calls = append(stub.calls, adapterID)
	return stub.bindings, stub.mappings, stub.err
}

type retirementStoreStub struct {
	writes    []RetireAdapterWrite
	retiredAt time.Time
	err       error
}

func (stub *retirementStoreStub) RetireAdapter(_ context.Context, write RetireAdapterWrite) (time.Time, error) {
	stub.writes = append(stub.writes, write)
	if stub.err != nil {
		return time.Time{}, stub.err
	}
	return stub.retiredAt, nil
}

func newRetirementService(
	ownership *ownershipReaderStub,
	store *retirementStoreStub,
	now time.Time,
) *Service {
	return NewService(Stores{Retirement: store}, Dependencies{
		Logger:    slog.New(slog.DiscardHandler),
		Now:       func() time.Time { return now },
		Ownership: ownership,
	})
}

func TestRetireAdapterWritesRetirementForUnownedAdapter(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.FixedZone("offset", 3600))
	original := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	ownership := &ownershipReaderStub{}
	store := &retirementStoreStub{retiredAt: original}
	retiredAt, err := newRetirementService(ownership, store, now).RetireAdapter(t.Context(), "homekit-pilot")
	if err != nil || !retiredAt.Equal(original) {
		t.Fatalf("RetireAdapter = %v, %v; want the store's effective time %v", retiredAt, err, original)
	}
	if len(ownership.calls) != 1 || ownership.calls[0] != "homekit-pilot" {
		t.Fatalf("ownership calls = %v", ownership.calls)
	}
	if len(store.writes) != 1 || store.writes[0].AdapterID != "homekit-pilot" ||
		!store.writes[0].RetiredAt.Equal(now) || store.writes[0].RetiredAt.Location() != time.UTC {
		t.Fatalf("store writes = %+v, want UTC %v", store.writes, now)
	}
}

func TestRetireAdapterRefusesOwnedAdapterBeforeStore(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name               string
		bindings, mappings int
	}{
		{"binding without mapping", 1, 0},
		{"mapping", 0, 2},
		{"both", 3, 4},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			store := &retirementStoreStub{}
			service := newRetirementService(
				&ownershipReaderStub{bindings: test.bindings, mappings: test.mappings}, store, time.Now(),
			)
			if _, err := service.RetireAdapter(t.Context(), "bridge"); !errors.Is(err, ErrAdapterOwnsDevices) {
				t.Fatalf("RetireAdapter error = %v, want ErrAdapterOwnsDevices", err)
			}
			if len(store.writes) != 0 {
				t.Fatalf("store was touched: %+v", store.writes)
			}
		})
	}
}

func TestRetireAdapterPropagatesOwnershipReadFailure(t *testing.T) {
	t.Parallel()
	cause := errors.New("database unavailable")
	store := &retirementStoreStub{}
	service := newRetirementService(&ownershipReaderStub{err: cause}, store, time.Now())
	_, err := service.RetireAdapter(t.Context(), "bridge")
	if !errors.Is(err, cause) || errors.Is(err, ErrAdapterOwnsDevices) {
		t.Fatalf("RetireAdapter error = %v, want the wrapped read failure only", err)
	}
	if len(store.writes) != 0 {
		t.Fatalf("store was touched: %+v", store.writes)
	}
}

func TestRetireAdapterRejectsInvalidAdapterIDBeforeDependencies(t *testing.T) {
	t.Parallel()
	ownership := &ownershipReaderStub{}
	store := &retirementStoreStub{}
	service := newRetirementService(ownership, store, time.Now())
	if _, err := service.RetireAdapter(t.Context(), "Bad.Adapter"); err == nil {
		t.Fatal("RetireAdapter accepted an invalid Adapter ID")
	}
	if len(ownership.calls) != 0 || len(store.writes) != 0 {
		t.Fatalf("dependencies called: ownership %v, store %+v", ownership.calls, store.writes)
	}
}

func TestRetireAdapterPassesStoreRefusalsThrough(t *testing.T) {
	t.Parallel()
	for _, refusal := range []error{ErrAdapterNotFound, ErrAdapterActive, ErrAdapterFunctionRunning} {
		store := &retirementStoreStub{err: refusal}
		_, err := newRetirementService(&ownershipReaderStub{}, store, time.Now()).RetireAdapter(t.Context(), "bridge")
		if !errors.Is(err, refusal) {
			t.Fatalf("RetireAdapter error = %v, want %v", err, refusal)
		}
	}
}
