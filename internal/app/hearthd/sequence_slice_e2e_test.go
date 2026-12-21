//go:build integration

package hearthd //nolint:testpackage // Reuse production Core and scripted Adapter fixtures.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/platform/db/dbtest"
	"github.com/mholtzscher/hearth/sdk/adapter"
)

type sequenceSliceStatus struct {
	TriggerID string     `json:"trigger_id"`
	Stage     int        `json:"stage"`
	DueAt     *time.Time `json:"due_at"`
	Deadline  *time.Time `json:"deadline"`
}

//nolint:paralleltest // Run the real Core scheduler and broker in isolation.
func TestSequenceObservationsProduceOneRunThroughCore(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	server := startLifecycleNATSServer(t)
	address, stop, runErrors := startDeviceFactsCore(ctx, t, server.ClientURL(), dbtest.MigratedPath(t))
	defer stopDeviceFactsCore(t, stop, runErrors)
	waitForCoreHealthz(ctx, t, address, runErrors)
	device := startSliceAdapter(ctx, t, server, address)
	defer device.stop()

	id := createSequenceSliceAutomation(ctx, t, address, device.powerEntityID)
	path := "/v1/automations/" + id
	status := func() sequenceSliceStatus {
		t.Helper()
		var detail struct {
			Statuses []sequenceSliceStatus `json:"sequence_statuses"`
		}
		readSequenceSliceDetail(ctx, t, address, path, &detail)
		if len(detail.Statuses) != 1 || detail.Statuses[0].TriggerID != "cycle" {
			t.Fatalf("want one cycle status, got %+v", detail.Statuses)
		}
		return detail.Statuses[0]
	}
	if _, err := device.publish(ctx); err != nil {
		t.Fatal(err)
	}

	// Stage 2 stays observable until the next report. Polling for either
	// one-second timer could miss it on a busy host.
	var waiting sequenceSliceStatus
	waitForMatrixCondition(t, 20*time.Second, func() (bool, error) {
		waiting = status()
		return waiting.Stage == 2, nil
	})
	if waiting.Deadline == nil || waiting.DueAt != nil {
		t.Fatalf("want stage 2 awaiting a report within the window, got %+v", waiting)
	}
	if count := conditionsHistoryCount(ctx, t, address, id); count != 0 {
		t.Fatalf("first confirmation produced %d decisions", count)
	}
	if _, err := device.session.PublishObservation(ctx, adapter.Observation{
		EntityID: device.powerEntityID, Value: json.RawMessage("false"),
		AdapterReceivedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}); err != nil {
		t.Fatal(err)
	}

	summary := waitForConditionsHistoryEntry(ctx, t, address, id, 0)
	if summary.Kind != "run" || summary.Cause.Kind != "sequence" {
		t.Fatalf("want sequence Run, got %+v", summary)
	}
	assertSequenceSliceRun(ctx, t, address, path+"/history/"+summary.ID, *waiting.Deadline)
	if reset := status(); reset.Stage != 1 || reset.DueAt != nil || reset.Deadline != nil {
		t.Fatalf("want reset after completion, got %+v", reset)
	}
	if count := conditionsHistoryCount(ctx, t, address, id); count != 1 {
		t.Fatalf("cycle produced %d decisions, want one", count)
	}
}

func createSequenceSliceAutomation(ctx context.Context, t *testing.T, address, entityID string) string {
	t.Helper()
	definition := fmt.Sprintf(`{
		"name":"Power cycle","enabled":true,
		"triggers":[{"id":"cycle","kind":"sequence","within_seconds":60,"stages":[
			{"kind":"held_state","entity_id":%[1]q,"for_seconds":1,
			 "comparisons":[{"value_pointer":"","operator":"eq","operand":true}]},
			{"kind":"held_state","entity_id":%[1]q,"for_seconds":1,
			 "comparisons":[{"value_pointer":"","operator":"eq","operand":false}]}
		]}],
		"steps":[{"id":"wait","kind":"delay","duration_ms":1}]
	}`, entityID)
	response := sliceRequest(ctx, t, http.MethodPost, address, "/v1/automations", bytes.NewBufferString(definition))
	defer response.Body.Close()
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("create sequence: %d %s", response.StatusCode, readSliceBody(t, response))
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(response.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	if created.ID == "" {
		t.Fatal("missing Automation ID")
	}
	return created.ID
}

func readSequenceSliceDetail(ctx context.Context, t *testing.T, address, path string, target any) {
	t.Helper()
	response := sliceRequest(ctx, t, http.MethodGet, address, path, nil)
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: %d %s", path, response.StatusCode, readSliceBody(t, response))
	}
	if err := json.NewDecoder(response.Body).Decode(target); err != nil {
		t.Fatal(err)
	}
}

func assertSequenceSliceRun(ctx context.Context, t *testing.T, address, path string, deadline time.Time) {
	t.Helper()
	var entry struct {
		Kind string `json:"kind"`
		Run  struct {
			Status            string   `json:"status"`
			MatchedTriggerIDs []string `json:"matched_trigger_ids"`
			Cause             struct {
				Kind     string `json:"kind"`
				Evidence struct {
					TriggerID string    `json:"trigger_id"`
					Deadline  time.Time `json:"deadline"`
					Stages    []struct {
						StartedAt   time.Time `json:"started_at"`
						DueAt       time.Time `json:"due_at"`
						ConfirmedAt time.Time `json:"confirmed_at"`
					} `json:"stages"`
				} `json:"evidence"`
			} `json:"cause"`
		} `json:"run"`
	}
	waitForMatrixCondition(t, 20*time.Second, func() (bool, error) {
		readSequenceSliceDetail(ctx, t, address, path, &entry)
		return entry.Run.Status != "running", nil
	})
	run := entry.Run
	if entry.Kind != "run" || run.Status != "succeeded" || run.Cause.Kind != "sequence" ||
		len(run.MatchedTriggerIDs) != 1 || run.MatchedTriggerIDs[0] != "cycle" {
		t.Fatalf("want successful cycle Run, got %+v", entry)
	}
	evidence := run.Cause.Evidence
	if evidence.TriggerID != "cycle" || !evidence.Deadline.Equal(deadline) || len(evidence.Stages) != 2 {
		t.Fatalf("want both stages and original deadline %s, got %+v", deadline, evidence)
	}
	for i, stage := range evidence.Stages {
		if stage.StartedAt.IsZero() || stage.DueAt.Sub(stage.StartedAt) != time.Second ||
			stage.ConfirmedAt.Before(stage.DueAt) {
			t.Fatalf("invalid hold evidence for stage %d: %+v", i+1, stage)
		}
	}
	first, last := evidence.Stages[0], evidence.Stages[1]
	if deadline.Sub(first.ConfirmedAt) != time.Minute || !last.StartedAt.After(first.ConfirmedAt) ||
		!last.ConfirmedAt.Before(deadline) {
		t.Fatalf("stages out of order or outside window: %+v", evidence)
	}
}
