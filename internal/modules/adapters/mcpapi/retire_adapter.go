package mcpapi

import (
	"context"

	mcptools "github.com/mholtzscher/hearth/internal/platform/mcpapi"
)

func registerRetireAdapter(server *mcptools.Server, h *handler) {
	mcptools.Register(server, mcptools.Tool[RetireAdapterInput, RetireAdapterReceipt]{
		Name:        "retire_adapter",
		Description: "Retire an offline Adapter that owns no Devices, without deleting its history. Repeating it returns the original retired_at.",
		Handler:     h.retireAdapter,
	})
}

type RetireAdapterInput struct {
	AdapterID adapterID `json:"adapter_id" doc:"subject-safe Adapter ID"`
}

type RetireAdapterReceipt struct {
	AdapterID string `json:"adapter_id"`
	RetiredAt string `json:"retired_at"`
	Retired   bool   `json:"retired"`
}

func (h *handler) retireAdapter(ctx context.Context, in RetireAdapterInput) (RetireAdapterReceipt, error) {
	retiredAt, err := h.adapters.RetireAdapter(ctx, string(in.AdapterID))
	if err != nil {
		return RetireAdapterReceipt{}, managementFailure(err)
	}
	return RetireAdapterReceipt{AdapterID: string(in.AdapterID), RetiredAt: formatTime(retiredAt), Retired: true}, nil
}
