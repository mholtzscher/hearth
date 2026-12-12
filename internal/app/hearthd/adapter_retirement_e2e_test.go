//go:build integration

package hearthd //nolint:testpackage // Verifies actual Core assembly and SDK transport boundaries.

import (
	"net/http"
	"slices"
	"testing"
	"time"

	adaptersapi "github.com/mholtzscher/hearth/internal/modules/adapters/httpapi"
	"github.com/mholtzscher/hearth/internal/platform/db/dbtest"
	"github.com/mholtzscher/hearth/sdk/adapter"
)

// A6/A10: an Adapter that releases its runtime can be retired and then vanishes
// from the default list, while its detail stays readable. A later claim by the
// same Adapter ID revives it with its earlier history.
func TestAdapterRetirementJourney(t *testing.T) {
	t.Parallel()
	broker := startLifecycleNATSServer(t)
	run := startFunctionCore(t, Config{
		HouseholdTimezone: "UTC",
		NATSURL:           broker.ClientURL(),
		SQLitePath:        dbtest.MigratedPath(t),
		Agent:             requiredAgentConfig(t),
	})
	client := newNonPoolingHTTPClient(t)
	const adapterID = "retirement-journey"
	detailPath := "/v1/adapters/" + adapterID
	connect := func() *adapter.Session {
		session, err := adapter.Connect(t.Context(), adapter.Config{
			AdapterID: adapterID, SoftwareName: "retirement-journey", SoftwareVersion: "1", NATSURL: broker.ClientURL(),
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = session.Close() })
		return session
	}
	getAdapter := func() adaptersapi.AdapterBody {
		return decodeNotification[adaptersapi.AdapterBody](
			t, successfulFunctionCoreRequest(t, client, run, http.MethodGet, detailPath, ""),
		)
	}
	listedIDs := func(query string) []string {
		page := decodeNotification[adaptersapi.AdapterCollectionBody](
			t, successfulFunctionCoreRequest(t, client, run, http.MethodGet, "/v1/adapters"+query, ""),
		)
		ids := make([]string, len(page.Items))
		for index, item := range page.Items {
			ids[index] = item.ID
		}
		return ids
	}
	waitForRuntimeStatus := func(status string) {
		t.Helper()
		waitForMatrixCondition(t, 15*time.Second, func() (bool, error) {
			body := getAdapter()
			return body.Health.Runtime != nil && body.Health.Runtime.Status == status, nil
		})
	}

	first := connect()
	waitForRuntimeStatus("online")
	if body := getAdapter(); body.RetiredAt != nil {
		t.Fatalf("online Adapter has retired_at: %+v", body)
	}
	// An online Adapter cannot be retired.
	status, raw, err := functionNetworkRequest(t.Context(), client, run.address, http.MethodDelete, detailPath, "")
	if err != nil || status != http.StatusConflict {
		t.Fatalf("retire online Adapter: %d %s %v", status, raw, err)
	}

	if err = first.Close(); err != nil {
		t.Fatal(err)
	}
	waitForRuntimeStatus("offline")
	status, raw, err = functionNetworkRequest(t.Context(), client, run.address, http.MethodDelete, detailPath, "")
	if err != nil || status != http.StatusNoContent || len(raw) != 0 {
		t.Fatalf("retire offline Adapter: %d %s %v", status, raw, err)
	}

	retired := getAdapter()
	if retired.RetiredAt == nil || retired.Health.Runtime == nil || retired.Health.Runtime.Status != "offline" {
		t.Fatalf("retired detail = %+v", retired)
	}
	if ids := listedIDs(""); slices.Contains(ids, adapterID) {
		t.Fatalf("default list shows the retired Adapter: %v", ids)
	}
	if ids := listedIDs("?include_retired=true"); !slices.Contains(ids, adapterID) {
		t.Fatalf("include_retired list hides the retired Adapter: %v", ids)
	}

	_ = connect()
	waitForRuntimeStatus("online")
	revived := getAdapter()
	if revived.RetiredAt != nil {
		t.Fatalf("revived detail still has retired_at: %+v", revived)
	}
	if ids := listedIDs(""); !slices.Contains(ids, adapterID) {
		t.Fatalf("default list hides the revived Adapter: %v", ids)
	}
	history := decodeNotification[adaptersapi.AdapterHealthTransitionCollectionBody](
		t,
		successfulFunctionCoreRequest(t, client, run, http.MethodGet, detailPath+"/health/history", ""),
	)
	if len(history.Items) < 2 {
		t.Fatalf("revived Adapter lost its health history: %+v", history)
	}
}
