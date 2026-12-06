package adapters

import (
	"context"
	"fmt"
	"log/slog"
	"time"
)

// AdapterOwnershipReader counts the Devices-owned Bindings and Entity mappings
// that still reference an Adapter. Assembly supplies it so Adapters never imports Devices.
type AdapterOwnershipReader interface {
	CountAdapterOwnership(ctx context.Context, adapterID string) (bindings int, mappings int, err error)
}

type RetireAdapterWrite struct {
	AdapterID string
	RetiredAt time.Time
}

// RetireAdapter hides an offline Adapter that owns nothing. It deletes nothing,
// and repeating it returns the original retired_at.
func (service *Service) RetireAdapter(ctx context.Context, adapterID string) (time.Time, error) {
	if err := ValidateAdapterID(adapterID); err != nil {
		return time.Time{}, err
	}
	bindings, mappings, err := service.dependencies.Ownership.CountAdapterOwnership(ctx, adapterID)
	if err != nil {
		return time.Time{}, fmt.Errorf("count Adapter ownership: %w", err)
	}
	if bindings > 0 || mappings > 0 {
		return time.Time{}, ErrAdapterOwnsDevices
	}
	retiredAt, err := service.stores.Retirement.RetireAdapter(ctx, RetireAdapterWrite{
		AdapterID: adapterID, RetiredAt: service.dependencies.Now().UTC(),
	})
	if err != nil {
		return time.Time{}, err
	}
	service.dependencies.Logger.InfoContext(ctx, "adapter retired",
		slog.String("event", "adapter.retired"), slog.String("adapter_id", adapterID))
	return retiredAt, nil
}
