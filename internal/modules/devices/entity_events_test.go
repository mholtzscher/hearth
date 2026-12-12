package devices_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/devices"
)

type entityEventRecordingSpy struct {
	devices.EntityEventRepository

	calls int
}

func (spy *entityEventRecordingSpy) RecordEntityEvent(
	_ context.Context, params devices.RecordEntityEventParams,
) (devices.EntityEventRecordResult, error) {
	spy.calls++
	return devices.EntityEventRecordResult{Outcome: devices.EntityEventOutcomeAccepted, RecordedAt: params.Now()}, nil
}

func TestEntityEventRecordingRejectsInvalidTrustedInput(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 9, 3, 9, 0, 0, 0, time.UTC)
	valid := devices.RecordEntityEventParams{
		AdapterID: "simulator", RuntimeID: "run_01890f47-7a6b-7c4d-8e9f-0123456789ab",
		Event: devices.EntityEvent{
			ID:            "evt_01890f47-7a6b-7c4d-8e9f-0123456789ab",
			EntityID:      "ent_01890f47-7a6b-7c4d-8e9f-0123456789ab",
			CorrelationID: "cor_01890f47-7a6b-7c4d-8e9f-0123456789ab",
			Name:          "single_press",
			EmittedAt:     now,
		},
		ReceivedAt: now,
	}
	for name, mutate := range map[string]func(*devices.RecordEntityEventParams){
		"invalid adapter":     func(p *devices.RecordEntityEventParams) { p.AdapterID = "Simulator" },
		"invalid runtime":     func(p *devices.RecordEntityEventParams) { p.RuntimeID = "run_not-a-uuid" },
		"invalid event ID":    func(p *devices.RecordEntityEventParams) { p.Event.ID = "evt_not-a-uuid" },
		"invalid entity":      func(p *devices.RecordEntityEventParams) { p.Event.EntityID = "nope" },
		"invalid correlation": func(p *devices.RecordEntityEventParams) { p.Event.CorrelationID = "cor_x" },
		"invalid name":        func(p *devices.RecordEntityEventParams) { p.Event.Name = "SinglePress" },
		"missing emitted_at":  func(p *devices.RecordEntityEventParams) { p.Event.EmittedAt = time.Time{} },
		"missing received_at": func(p *devices.RecordEntityEventParams) { p.ReceivedAt = time.Time{} },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repository := &entityEventRecordingSpy{}
			service := devices.NewService(devices.Stores{EntityEvents: repository}, nil, nil, devices.Dependencies{})
			input := valid
			mutate(&input)
			_, err := service.RecordEntityEvent(
				t.Context(), input.AdapterID, input.RuntimeID, input.Event, input.ReceivedAt,
			)
			if !errors.Is(err, devices.ErrInvalidEntityEvent) || repository.calls != 0 {
				t.Fatalf("error = %v, calls = %d; want invalid event and no calls", err, repository.calls)
			}
		})
	}
}
