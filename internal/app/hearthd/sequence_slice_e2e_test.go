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
	Rearming  bool       `json:"rearming"`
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

	definition := fmt.Sprintf(`{
		"name":"Power cycle","enabled":true,
		"triggers":[{"id":"cycle","kind":"sequence","within_seconds":60,"stages":[
			{"entity_id":%[1]q,"for_seconds":1,
			 "comparisons":[{"value_pointer":"","operator":"eq","operand":true}]},
			{"entity_id":%[1]q,"for_seconds":1,
			 "comparisons":[{"value_pointer":"","operator":"eq","operand":false}]}
		]}],
		"steps":[{"id":"wait","kind":"delay","duration_ms":1}]
	}`, device.powerEntityID)
	id := createSequenceSliceAutomation(ctx, t, address, definition)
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
	if waiting.Rearming || waiting.Deadline == nil || waiting.DueAt != nil {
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

	_, evidence := waitForSequenceSliceRun(ctx, t, address, id, "cycle", 2)
	first, last := evidence.Stages[0], evidence.Stages[1]
	if evidence.Deadline == nil || !evidence.Deadline.Equal(*waiting.Deadline) ||
		evidence.Deadline.Sub(first.ConfirmedAt) != time.Minute || !last.StartedAt.After(first.ConfirmedAt) ||
		!last.ConfirmedAt.Before(*evidence.Deadline) {
		t.Fatalf("want ordered stages within original deadline %s, got %+v", waiting.Deadline, evidence)
	}
	if reset := status(); reset.Stage != 1 || !reset.Rearming || reset.DueAt != nil || reset.Deadline != nil {
		t.Fatalf("want stage 1 rearming after completion, got %+v", reset)
	}

	// One true report stops matching the final stage and starts the first.
	if _, err := device.publish(ctx); err != nil {
		t.Fatal(err)
	}
	waitForMatrixCondition(t, 20*time.Second, func() (bool, error) {
		next := status()
		return next.Stage == 2 && !next.Rearming && next.Deadline != nil &&
			next.Deadline.After(*waiting.Deadline), nil
	})
	if count := conditionsHistoryCount(ctx, t, address, id); count != 1 {
		t.Fatalf("cycle produced %d decisions, want one", count)
	}
}

func createSequenceSliceAutomation(ctx context.Context, t *testing.T, address, definition string) string {
	t.Helper()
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

type sequenceSliceEvidence struct {
	TriggerID string     `json:"trigger_id"`
	Deadline  *time.Time `json:"deadline"`
	Stages    []struct {
		StartedAt   time.Time `json:"started_at"`
		DueAt       time.Time `json:"due_at"`
		ConfirmedAt time.Time `json:"confirmed_at"`
	} `json:"stages"`
}

func waitForSequenceSliceRun(
	ctx context.Context, t *testing.T, address, id, triggerID string, stages int,
) (branchingHistoryRun, sequenceSliceEvidence) {
	t.Helper()
	path := "/v1/automations/" + id + "/history"
	var historyID string
	waitForMatrixCondition(t, 20*time.Second, func() (bool, error) {
		var page struct {
			Items []struct {
				ID     string                     `json:"id"`
				Kind   string                     `json:"kind"`
				Status string                     `json:"status"`
				Cause  map[string]json.RawMessage `json:"cause"`
			} `json:"items"`
		}
		readSequenceSliceDetail(ctx, t, address, path, &page)
		if len(page.Items) == 0 {
			return false, nil
		}
		item := page.Items[0]
		if len(page.Items) != 1 || item.ID == "" || item.Kind != "run" ||
			len(item.Cause) != 1 || string(item.Cause["kind"]) != `"sequence"` {
			t.Fatalf("want one Run with compact sequence cause, got %+v", page)
		}
		historyID = item.ID
		return item.Status != "running", nil
	})
	var entry struct {
		Kind string          `json:"kind"`
		Run  json.RawMessage `json:"run"`
	}
	readSequenceSliceDetail(ctx, t, address, path+"/"+historyID, &entry)
	var run branchingHistoryRun
	if err := json.Unmarshal(entry.Run, &run); err != nil {
		t.Fatal(err)
	}
	if entry.Kind != "run" || run.ID != historyID || run.Status != "succeeded" ||
		run.Cause.Kind != "sequence" || run.Cause.Fact != nil ||
		len(run.MatchedTriggerIDs) != 1 || run.MatchedTriggerIDs[0] != triggerID {
		t.Fatalf("want successful sequence Run for %s, got %s", triggerID, entry.Run)
	}
	var detail struct {
		Cause struct {
			Evidence sequenceSliceEvidence `json:"evidence"`
		} `json:"cause"`
	}
	if err := json.Unmarshal(entry.Run, &detail); err != nil {
		t.Fatal(err)
	}
	evidence := detail.Cause.Evidence
	if evidence.TriggerID != triggerID || len(evidence.Stages) != stages {
		t.Fatalf("want %d stages for %s, got %+v", stages, triggerID, evidence)
	}
	for i, stage := range evidence.Stages {
		if stage.StartedAt.IsZero() || stage.DueAt.Sub(stage.StartedAt) != time.Second ||
			stage.ConfirmedAt.Before(stage.DueAt) {
			t.Fatalf("invalid hold evidence for stage %d: %+v", i+1, stage)
		}
	}
	return run, evidence
}
