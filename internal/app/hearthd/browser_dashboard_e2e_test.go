//go:build integration

package hearthd //nolint:testpackage // Reuses production Core and scripted Adapter fixtures.

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/platform/db/dbtest"
)

func TestBrowserDashboardJourney(t *testing.T) {
	t.Parallel()
	if os.Getenv("HEARTH_BROWSER_E2E") != "1" {
		t.Skip("set HEARTH_BROWSER_E2E=1 with web/dist and Chromium available")
	}

	broker := startLifecycleNATSServer(t)
	agent := requiredAgentConfig(t)
	agent.ChatModel = &stubAgentChatModel{}
	agent.StarterQuestions.Enabled = new(bool)
	core := startFunctionCore(t, Config{
		HouseholdTimezone: "UTC",
		NATSURL:           broker.ClientURL(),
		SQLitePath:        dbtest.MigratedPath(t),
		Agent:             agent,
	})
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	office := startSliceAdapter(ctx, t, broker, core.address)
	defer office.stop()

	body := fmt.Sprintf(`{"definition":{
		"schema_version":1,"catalog_version":"hearth.dashboard/v1","title":"Office",
		"spec":{"root":"light","elements":{"light":{"type":"ToggleTile","props":{
			"label":"Office light",
			"source":{"kind":"entity-state","entity_id":%q,"entity_type":"hearth.power/v1"}
		}}}}
	}}`, office.powerEntityID)
	saved := decodeNotification[journeyDashboard](t, dashboardRequest(
		t, newNonPoolingHTTPClient(t), core, http.MethodPost, "/v1/dashboards", body, http.StatusCreated,
	))

	cmd := exec.CommandContext(ctx, "node", "--import", "tsx", "scripts/browser-dashboard-e2e.ts",
		"http://"+core.address, saved.ID, office.powerEntityID)
	cmd.Dir = "../../../web"
	cmd.WaitDelay = 5 * time.Second
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("browser dashboard journey: %v\n%s", err, output)
	}
}
