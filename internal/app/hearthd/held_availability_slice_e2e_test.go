//go:build e2e

package hearthd //nolint:testpackage // Tests exercise package-private assembly and lifecycle behavior.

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

// TestHeldAvailabilityEntityReportProducesRunThroughCore protects the D2-D3 wire
// contract end to end: an Adapter's Entity becomes unavailable, Devices publishes
// an Availability Fact, Automations decodes it, starts a hold, and admits it with
// the status and reason code Core read at expiry.
//
//nolint:paralleltest // A full Core and broker are timing-sensitive under concurrent slice tests.
func TestHeldAvailabilityEntityReportProducesRunThroughCore(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	server := startLifecycleNATSServer(t)
	databasePath := dbtest.MigratedPath(t)
	httpAddress, stopCore, runErrors := startDeviceFactsCore(ctx, t, server.ClientURL(), databasePath)
	defer stopDeviceFactsCore(t, stopCore, runErrors)
	waitForCoreHealthz(ctx, t, httpAddress, runErrors)

	device := startSliceAdapter(ctx, t, server, httpAddress)
	defer device.stop()
	if err := device.session.SetHealth(ctx, adapter.HealthReport{
		Status: adapter.HealthHealthy, SourceObservedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	waitForEntityAvailability(ctx, t, httpAddress, device.powerEntityID, "available")

	automationID := createHeldAvailabilitySliceAutomation(
		ctx, t, httpAddress, device.powerEntityID,
	)
	if err := device.session.SetHealth(ctx, adapter.HealthReport{
		Status: adapter.HealthUnhealthy, SourceObservedAt: time.Now().UTC(),
		ReasonCode: "adapter.offline",
	}); err != nil {
		t.Fatal(err)
	}
	waitForEntityAvailability(ctx, t, httpAddress, device.powerEntityID, "unavailable")
	historyID := waitForHeldAvailabilityRun(ctx, t, httpAddress, automationID)
	assertHeldAvailabilityRun(ctx, t, httpAddress, automationID, historyID)
}

func createHeldAvailabilitySliceAutomation(
	ctx context.Context,
	t *testing.T,
	httpAddress, entityID string,
) string {
	t.Helper()
	definition := fmt.Sprintf(`{
		"name": "Report an offline sensor",
		"enabled": true,
		"triggers": [{"id":"offline","kind":"held_availability","entity_id":%q,
			"statuses":["unavailable"],"for_seconds":1}],
		"steps": [{"id":"read","kind":"read_state","entity_id":%q,"value_pointer":""}]
	}`, entityID, entityID)
	response := sliceRequest(ctx, t, http.MethodPost, httpAddress, "/v1/automations",
		bytes.NewBufferString(definition))
	defer response.Body.Close()
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("create held-availability automation status = %d, body = %s",
			response.StatusCode, readSliceBody(t, response))
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(response.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	if created.ID == "" {
		t.Fatal("created held-availability automation has no identity")
	}
	return created.ID
}

func waitForEntityAvailability(
	ctx context.Context,
	t *testing.T,
	httpAddress, entityID, want string,
) {
	t.Helper()
	waitForMatrixCondition(t, 15*time.Second, func() (bool, error) {
		response := sliceRequest(ctx, t, http.MethodGet, httpAddress,
			"/v1/entities/"+entityID, nil)
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return false, fmt.Errorf("entity status = %d", response.StatusCode)
		}
		var body struct {
			Availability struct {
				Status string `json:"status"`
			} `json:"availability"`
		}
		if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
			return false, err
		}
		return body.Availability.Status == want, nil
	})
}

func waitForHeldAvailabilityRun(
	ctx context.Context,
	t *testing.T,
	httpAddress, automationID string,
) string {
	t.Helper()
	var historyID string
	waitForMatrixCondition(t, 20*time.Second, func() (bool, error) {
		response := sliceRequest(ctx, t, http.MethodGet, httpAddress,
			"/v1/automations/"+automationID+"/history", nil)
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return false, fmt.Errorf("history status = %d", response.StatusCode)
		}
		var page struct {
			Items []struct {
				ID     string          `json:"id"`
				Kind   string          `json:"kind"`
				Status string          `json:"status"`
				Cause  conditionsCause `json:"cause"`
			} `json:"items"`
		}
		if err := json.NewDecoder(response.Body).Decode(&page); err != nil {
			return false, err
		}
		if len(page.Items) > 1 {
			return false, fmt.Errorf("held-availability history contains %d outcomes, want one", len(page.Items))
		}
		if len(page.Items) == 0 {
			return false, nil
		}
		item := page.Items[0]
		if item.Kind != "run" || item.Cause.Kind != "held_availability" || item.Status == "running" {
			return false, nil
		}
		historyID = item.ID
		return true, nil
	})
	if historyID == "" {
		t.Fatal("held-availability Run never reached terminal history")
	}
	return historyID
}

func assertHeldAvailabilityRun(
	ctx context.Context,
	t *testing.T,
	httpAddress, automationID, historyID string,
) {
	t.Helper()
	response := sliceRequest(ctx, t, http.MethodGet, httpAddress,
		"/v1/automations/"+automationID+"/history/"+historyID, nil)
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("held-availability history detail status = %d, body = %s",
			response.StatusCode, readSliceBody(t, response))
	}
	var entry struct {
		Kind string `json:"kind"`
		Run  *struct {
			Status string `json:"status"`
			Cause  struct {
				Kind     string `json:"kind"`
				Evidence *struct {
					TriggerID  string    `json:"trigger_id"`
					StartedAt  time.Time `json:"started_at"`
					DueAt      time.Time `json:"due_at"`
					Status     string    `json:"status"`
					ReasonCode string    `json:"reason_code"`
				} `json:"evidence"`
			} `json:"cause"`
		} `json:"run"`
	}
	if err := json.NewDecoder(response.Body).Decode(&entry); err != nil {
		t.Fatal(err)
	}
	if entry.Kind != "run" || entry.Run == nil || entry.Run.Status != "succeeded" {
		t.Fatalf("held-availability detail = %#v", entry)
	}
	evidence := entry.Run.Cause.Evidence
	if entry.Run.Cause.Kind != "held_availability" || evidence == nil ||
		evidence.TriggerID != "offline" || evidence.Status != "unavailable" ||
		evidence.ReasonCode != "adapter.offline" ||
		evidence.StartedAt.IsZero() || evidence.DueAt.Sub(evidence.StartedAt) != time.Second {
		t.Fatalf("held-availability evidence = %#v", evidence)
	}
}
