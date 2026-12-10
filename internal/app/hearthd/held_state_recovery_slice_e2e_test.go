//go:build e2e

package hearthd //nolint:testpackage // Tests exercise package-private assembly and lifecycle behavior.

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	platformdb "github.com/mholtzscher/hearth/internal/platform/db"
	"github.com/mholtzscher/hearth/internal/platform/db/dbtest"
)

// TestHeldStateSurvivesRestartOrReturnsMissedDeadlineToIdle protects A1 and A2
// at the Core boundary. Two Automations start a hold from one live Observation:
// one deadline is still in the future when Core restarts, the other passes while
// Core is down. After the restart the future hold must keep its deadline and
// admit at it, while the missed hold must be idle and contribute no Run or Skip.
// It fails if startup clears every pending hold, resumes a missed hold late, or
// invents history for the missed deadline.
//
//nolint:paralleltest // A full Core and broker are timing-sensitive under concurrent slice tests.
func TestHeldStateSurvivesRestartOrReturnsMissedDeadlineToIdle(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	server := startLifecycleNATSServer(t)
	databasePath := dbtest.MigratedPath(t)
	holds, err := platformdb.Open(ctx, databasePath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holds.Close() }()

	firstAddress, stopFirst, firstErrors := startDeviceFactsCore(
		ctx, t, server.ClientURL(), databasePath,
	)
	waitForCoreHealthz(ctx, t, firstAddress, firstErrors)
	waitForCoreReady(ctx, t, firstAddress, firstErrors)
	device := startSliceAdapter(ctx, t, server, firstAddress)
	defer device.stop()

	keptID := createHeldStateRecoveryAutomation(ctx, t, firstAddress, device.powerEntityID, 30)
	missedID := createHeldStateRecoveryAutomation(ctx, t, firstAddress, device.powerEntityID, 5)
	if _, err = device.publish(ctx); err != nil {
		t.Fatal(err)
	}
	waitForPendingHeldStateHolds(ctx, t, holds, keptID, missedID)
	keptDue := heldStateDue(ctx, t, holds, keptID)
	missedDue := heldStateDue(ctx, t, holds, missedID)

	// Stop Core before either deadline, then let the short deadline pass while no
	// Core process can admit it.
	stopDeviceFactsCore(t, stopFirst, firstErrors)
	waitUntilOrFail(ctx, t, missedDue.Add(500*time.Millisecond))

	secondAddress, stopSecond, secondErrors := startDeviceFactsCore(
		ctx, t, server.ClientURL(), databasePath,
	)
	// Cleanup runs after the deferred device stop, so the Adapter releases its
	// Session while Core can still acknowledge it.
	t.Cleanup(func() { stopDeviceFactsCore(t, stopSecond, secondErrors) })
	waitForCoreHealthz(ctx, t, secondAddress, secondErrors)
	waitForCoreReady(ctx, t, secondAddress, secondErrors)

	assertHeldStateHoldPhase(ctx, t, holds, missedID, "idle")
	if count := conditionsHistoryCount(ctx, t, secondAddress, missedID); count != 0 {
		t.Fatalf("missed hold produced %d history entries, want none", count)
	}

	historyID := waitForHeldStateRecoveryRun(ctx, t, secondAddress, keptID)
	assertHeldStateRecoveryRun(ctx, t, secondAddress, keptID, historyID, keptDue)
	assertHeldStateHoldPhase(ctx, t, holds, keptID, "consumed")
	assertHeldStateHoldPhase(ctx, t, holds, missedID, "idle")
	if count := conditionsHistoryCount(ctx, t, secondAddress, missedID); count != 0 {
		t.Fatalf("missed hold gained %d history entries after the kept hold admitted", count)
	}
}

// createHeldStateRecoveryAutomation POSTs one enabled Automation whose held
// Trigger records the power Entity after it stays true for forSeconds. The
// read_state Step captures the reading without producing another Observation.
func createHeldStateRecoveryAutomation(
	ctx context.Context,
	t *testing.T,
	httpAddress, entityID string,
	forSeconds int,
) string {
	t.Helper()
	definition := fmt.Sprintf(`{
		"name": "Record light left on for %d seconds",
		"enabled": true,
		"triggers": [{"id":"light_on","kind":"held_state","entity_id":%q,
			"comparisons":[{"value_pointer":"","operator":"eq","operand":true}],
			"for_seconds":%d}],
		"steps": [{"id":"read","kind":"read_state","entity_id":%q,"value_pointer":""}]
	}`, forSeconds, entityID, forSeconds, entityID)
	response := sliceRequest(ctx, t, http.MethodPost, httpAddress, "/v1/automations",
		bytes.NewBufferString(definition))
	defer response.Body.Close()
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("create held-state automation status = %d, body = %s",
			response.StatusCode, readSliceBody(t, response))
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(response.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	if created.ID == "" {
		t.Fatal("created held-state automation has no identity")
	}
	return created.ID
}

func waitForPendingHeldStateHolds(
	ctx context.Context,
	t *testing.T,
	database *sql.DB,
	automationIDs ...string,
) {
	t.Helper()
	waitForMatrixCondition(t, 15*time.Second, func() (bool, error) {
		for _, automationID := range automationIDs {
			var phase string
			err := database.QueryRowContext(ctx,
				"SELECT phase FROM automation_holds WHERE automation_id = ?", automationID,
			).Scan(&phase)
			if errors.Is(err, sql.ErrNoRows) {
				return false, nil
			}
			if err != nil {
				return false, err
			}
			if phase != "pending" {
				return false, nil
			}
		}
		return true, nil
	})
}

func heldStateDue(ctx context.Context, t *testing.T, database *sql.DB, automationID string) time.Time {
	t.Helper()
	var raw string
	if err := database.QueryRowContext(ctx, `SELECT due_at FROM automation_holds
		WHERE automation_id = ? AND phase = 'pending'`, automationID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	due, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		t.Fatal(err)
	}
	return due
}

func assertHeldStateHoldPhase(
	ctx context.Context,
	t *testing.T,
	database *sql.DB,
	automationID, want string,
) {
	t.Helper()
	var (
		phase     string
		startedAt sql.NullString
		dueAt     sql.NullString
	)
	if err := database.QueryRowContext(ctx, `SELECT phase, started_at, due_at FROM automation_holds
		WHERE automation_id = ?`, automationID).Scan(&phase, &startedAt, &dueAt); err != nil {
		t.Fatal(err)
	}
	if phase != want {
		t.Fatalf("hold phase = %q, want %q", phase, want)
	}
	if want != "pending" && (startedAt.Valid || dueAt.Valid) {
		t.Fatalf("non-pending hold keeps started %q due %q", startedAt.String, dueAt.String)
	}
}

func waitUntilOrFail(ctx context.Context, t *testing.T, at time.Time) {
	t.Helper()
	timer := time.NewTimer(time.Until(at))
	defer timer.Stop()
	select {
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	case <-timer.C:
	}
}

func waitForHeldStateRecoveryRun(
	ctx context.Context,
	t *testing.T,
	httpAddress, automationID string,
) string {
	t.Helper()
	var historyID string
	waitForMatrixCondition(t, 40*time.Second, func() (bool, error) {
		response := sliceRequest(ctx, t, http.MethodGet, httpAddress,
			"/v1/automations/"+automationID+"/history", nil)
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return false, fmt.Errorf("history status = %d", response.StatusCode)
		}
		var page struct {
			Items []struct {
				ID     string `json:"id"`
				Kind   string `json:"kind"`
				Status string `json:"status"`
			} `json:"items"`
		}
		if err := json.NewDecoder(response.Body).Decode(&page); err != nil {
			return false, err
		}
		if len(page.Items) > 1 {
			return false, fmt.Errorf("surviving hold history contains %d outcomes, want one", len(page.Items))
		}
		if len(page.Items) == 0 {
			return false, nil
		}
		if page.Items[0].Kind != "run" || page.Items[0].Status == "running" {
			return false, nil
		}
		historyID = page.Items[0].ID
		return true, nil
	})
	if historyID == "" {
		t.Fatal("surviving held-state Run never reached terminal history")
	}
	return historyID
}

func assertHeldStateRecoveryRun(
	ctx context.Context,
	t *testing.T,
	httpAddress, automationID, historyID string,
	dueAt time.Time,
) {
	t.Helper()
	response := sliceRequest(ctx, t, http.MethodGet, httpAddress,
		"/v1/automations/"+automationID+"/history/"+historyID, nil)
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("held-state history detail status = %d, body = %s",
			response.StatusCode, readSliceBody(t, response))
	}
	var entry struct {
		Kind string         `json:"kind"`
		Run  *conditionsRun `json:"run"`
	}
	if err := json.NewDecoder(response.Body).Decode(&entry); err != nil {
		t.Fatal(err)
	}
	if entry.Kind != "run" || entry.Run == nil {
		t.Fatalf("history detail = %#v, want Run", entry)
	}
	run := entry.Run
	if run.Cause.Kind != "held_state" || run.Status != "succeeded" {
		t.Fatalf("held-state Run cause/status = %q/%q", run.Cause.Kind, run.Status)
	}
	if len(run.MatchedTriggerIDs) != 1 || run.MatchedTriggerIDs[0] != "light_on" {
		t.Fatalf("held-state Run matched triggers = %v, want [light_on]", run.MatchedTriggerIDs)
	}
	evidence := run.Cause.Evidence
	if evidence == nil || evidence.TriggerID != "light_on" {
		t.Fatalf("held-state evidence = %#v", evidence)
	}
	if !evidence.DueAt.Equal(dueAt) {
		t.Fatalf("held-state evidence due = %s, want retained deadline %s", evidence.DueAt, dueAt)
	}
	if got := evidence.DueAt.Sub(evidence.StartedAt); got != 30*time.Second {
		t.Fatalf("held-state evidence duration = %s, want 30s", got)
	}
}
