//go:build integration

package homekit_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	natsgo "github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	homekitapp "github.com/mholtzscher/hearth/adapters/homekit/app"
	homekitbridge "github.com/mholtzscher/hearth/adapters/homekit/bridge"
	"github.com/mholtzscher/hearth/internal/app/hearthd"
	adaptersapi "github.com/mholtzscher/hearth/internal/modules/adapters/httpapi"
	adaptersmcp "github.com/mholtzscher/hearth/internal/modules/adapters/mcpapi"
	devicesnats "github.com/mholtzscher/hearth/internal/modules/devices/nats"
	"github.com/mholtzscher/hearth/internal/platform/db/dbtest"
	"github.com/mholtzscher/hearth/internal/process/telemetry"
	"github.com/mholtzscher/hearth/sdk/adapter"
	"github.com/mholtzscher/hearth/sdk/adapter/adaptertest/scripted"
	"github.com/mholtzscher/hearth/tests/journeys/internal/coretest"
)

const homekitJourneyAdapter = "homekit-journey"

type homekitJourneyAccessory struct {
	DeviceID string `json:"device_id"`
	Kind     string `json:"kind"`
	Status   string `json:"status"`
	AID      uint64 `json:"aid"`
	Entities []struct {
		EntityID string `json:"entity_id"`
		Role     string `json:"role"`
	} `json:"entities"`
}

type homekitJourneyList struct {
	Paired         bool                      `json:"paired"`
	AccessoryCount int                       `json:"accessory_count"`
	AccessoryLimit int                       `json:"accessory_limit"`
	Accessories    []homekitJourneyAccessory `json:"accessories"`
	Candidates     []struct {
		DeviceID string `json:"device_id"`
	} `json:"candidates"`
}

// This uses only a synthetic SDK light. HAP runs normally with loopback mDNS
// and a private store; no controller is paired and no household resource is used.
func TestHomeKitFunctionsThroughProductionCore(t *testing.T) {
	t.Parallel()
	broker := startLifecycleNATSServer(t)
	coreAddr := coretest.StartWithConfig(t, hearthd.Config{
		HouseholdTimezone: "UTC", NATSURL: broker.ClientURL(),
		SQLitePath: dbtest.MigratedPath(t), Agent: requiredAgentConfig(t),
	})
	client := newNonPoolingHTTPClient(t)

	session, err := adapter.Connect(t.Context(), adapter.Config{
		AdapterID: "homekit-synthetic-light", SoftwareName: "synthetic-homekit-light",
		SoftwareVersion: "1", NATSURL: broker.ClientURL(), Logger: slog.New(slog.DiscardHandler),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	light, err := scripted.New(session, []scripted.DeviceSpec{{
		BindingKey: "light", Name: "Synthetic light", Kind: "light",
		Entities: []scripted.EntitySpec{{
			Key: "power", Name: "Power", Type: "hearth.power/v1",
			Support: map[string]any{"state": map[string]any{}, "operations": map[string]any{"set": map[string]any{}}},
			Initial: false,
		}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	binding, err := session.Register(t.Context(), light.Registrations()[0])
	if err != nil {
		t.Fatal(err)
	}
	if err = light.Attach([]adapter.Binding{binding}); err != nil {
		t.Fatal(err)
	}
	if err = light.Initialize(t.Context()); err != nil {
		t.Fatal(err)
	}
	powerID := string(bindingEntityID(t, binding, "power"))
	assertPagedHomeKitInventory(t, session, coreAddr, powerID)

	_, portText, err := net.SplitHostPort(freeSimulatorControlAddr(t))
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	name := "Hearth E2E " + portText
	natsURL := broker.ClientURL()
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	ctx, cancel := context.WithCancel(t.Context())
	dataDir := filepath.Join(t.TempDir(), "bridge")
	finished := make(chan struct{})
	var runErr error
	go func() {
		runErr = homekitapp.Run(ctx, homekitapp.Config{
			AdapterID: homekitJourneyAdapter, NATSURL: &natsURL, CoreURL: "http://" + coreAddr,
			DataDir: dataDir, BridgeName: &name, ListenPort: &port, Interfaces: []string{"lo"},
		}, logger)
		close(finished)
	}()
	stopped := false
	completed := false
	stop := func() {
		t.Helper()
		if stopped {
			return
		}
		stopped = true
		cancel()
		select {
		case <-finished:
			completed = true
			if runErr != nil {
				t.Errorf("HomeKit app exited with an error: %v", runErr)
			}
		case <-time.After(20 * time.Second):
			t.Error("HomeKit app did not stop")
		}
	}
	t.Cleanup(stop)

	revision := homekitJourneyCatalog(t, client, coreAddr, finished, &runErr)
	waitForMatrixCondition(t, 5*time.Second, func() (bool, error) {
		raw := homekitJourneyRequest(t, client, coreAddr, http.MethodGet, "/v1/adapters/"+homekitJourneyAdapter, "")
		var status adaptersapi.AdapterBody
		homekitJourneyDecode(t, raw, &status)
		return status.Health.Status == "healthy", nil
	})
	runtimeID := assertHomeKitRuntimeOnline(t, client, coreAddr)
	info := assertHomeKitInventoryJourney(t, client, coreAddr, revision, binding, powerID)
	assertHomeKitFunctionAdmission(t, client, coreAddr, revision)
	reset := homekitJourneyInvoke(t, client, coreAddr, revision, "reset_pairing",
		`{"confirm":"reset_all_homekit_pairings"}`, "succeeded", "")
	var replacement homekitJourneyPairing
	homekitJourneyDecode(t, reset.Result, &replacement)
	if replacement.Paired || replacement.SetupURI == "" || replacement.SetupURI == info.SetupURI {
		t.Fatal("reset_pairing did not rotate the unpaired setup identity")
	}
	assertHomeKitExposureSurvivedReset(t, client, coreAddr, revision, binding.DeviceID)
	assertHomeKitListThroughMCP(t, coreAddr, revision, binding.DeviceID)
	assertHomeKitReconcilesAfterFactConsumerLoss(t, client, coreAddr, broker.ClientURL(), revision, powerID)
	stop()
	assertHomeKitRuntimeOffline(t, client, coreAddr, runtimeID)
	if completed && (hasHomeKitCredential(logs.String(), info) || hasHomeKitCredential(logs.String(), replacement)) {
		t.Error("HomeKit process logs contain a pairing credential")
	}
}

// assertHomeKitRuntimeOnline proves production Core records the running HomeKit
// process with its executable identity and returns the runtime identity later
// observed offline.
func assertHomeKitRuntimeOnline(t *testing.T, client *http.Client, coreAddr string) string {
	t.Helper()
	var runtime *adaptersapi.AdapterRuntimeEvidenceBody
	waitForMatrixCondition(t, 5*time.Second, func() (bool, error) {
		raw := homekitJourneyRequest(t, client, coreAddr, http.MethodGet, "/v1/adapters/"+homekitJourneyAdapter, "")
		var body adaptersapi.AdapterBody
		homekitJourneyDecode(t, raw, &body)
		runtime = body.Health.Runtime
		return runtime != nil && runtime.Status == "online", nil
	})
	if runtime.ID == "" {
		t.Fatal("Core reported no Adapter runtime identity")
	}
	if runtime.SoftwareName != homekitapp.SoftwareName || runtime.SoftwareVersion != telemetry.Version {
		t.Fatalf("Core reported runtime software %q %q, want %q %q",
			runtime.SoftwareName, runtime.SoftwareVersion, homekitapp.SoftwareName, telemetry.Version)
	}
	return runtime.ID
}

// assertHomeKitRuntimeOffline proves the released Session ends the same runtime
// it claimed, rather than leaving an online identity behind.
func assertHomeKitRuntimeOffline(
	t *testing.T, client *http.Client, coreAddr, runtimeID string,
) {
	t.Helper()
	var runtime *adaptersapi.AdapterRuntimeEvidenceBody
	waitForMatrixCondition(t, 5*time.Second, func() (bool, error) {
		raw := homekitJourneyRequest(t, client, coreAddr, http.MethodGet, "/v1/adapters/"+homekitJourneyAdapter, "")
		var body adaptersapi.AdapterBody
		homekitJourneyDecode(t, raw, &body)
		runtime = body.Health.Runtime
		return runtime != nil && runtime.Status == "offline" && runtime.ID == runtimeID, nil
	})
	if runtime.SoftwareName != homekitapp.SoftwareName || runtime.SoftwareVersion != telemetry.Version {
		t.Fatalf("released runtime software = %q %q, want %q %q",
			runtime.SoftwareName, runtime.SoftwareVersion, homekitapp.SoftwareName, telemetry.Version)
	}
}

func assertHomeKitReconcilesAfterFactConsumerLoss(
	t *testing.T, client *http.Client, coreAddr, natsURL, revision, powerID string,
) {
	t.Helper()
	conn, err := natsgo.Connect(natsURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	js, err := jetstream.New(conn)
	if err != nil {
		t.Fatal(err)
	}
	stream, err := js.Stream(t.Context(), devicesnats.DeviceFactStreamName)
	if err != nil {
		t.Fatal(err)
	}
	consumers := stream.ListConsumers(t.Context())
	var homekitConsumer string
	for info := range consumers.Info() {
		if slices.Contains(info.Config.FilterSubjects, "hearth.v1.core.fact.entity.*.observation.*") {
			homekitConsumer = info.Name
		}
	}
	if err = consumers.Err(); err != nil || homekitConsumer == "" {
		t.Fatalf("find HomeKit's Device Fact consumer: %v", err)
	}
	before := homekitJourneyInvoke(t, client, coreAddr, revision, "list_accessories", `{}`, "succeeded", "")
	var previous homekitJourneyList
	homekitJourneyDecode(t, before.Result, &previous)
	if len(previous.Accessories) != 1 || previous.Accessories[0].Status != "reachable" {
		t.Fatal("synthetic light must be reachable before disabling it")
	}
	disableHomeKitFixtureEntity(t, coreAddr, client, powerID)
	if err = stream.DeleteConsumer(t.Context(), homekitConsumer); err != nil {
		t.Fatal(err)
	}
	waitForMatrixCondition(t, 5*time.Second, func() (bool, error) {
		raw := homekitJourneyRequest(t, client, coreAddr, http.MethodPost,
			"/v1/adapters/"+homekitJourneyAdapter+"/functions/list_accessories/invocations",
			`{"catalog_revision":`+strconv.Quote(revision)+`,"arguments":{}}`)
		var invocation adaptersapi.InvocationBody
		homekitJourneyDecode(t, raw, &invocation)
		if invocation.Status != "succeeded" {
			return false, fmt.Errorf("list_accessories after Fact consumer loss: %s", invocation.Status)
		}
		var list homekitJourneyList
		homekitJourneyDecode(t, invocation.Result, &list)
		return len(list.Accessories) == 1 && list.Accessories[0].Status == "unreachable", nil
	})
}

func disableHomeKitFixtureEntity(t *testing.T, coreAddr string, client *http.Client, id string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPatch, "http://"+coreAddr+"/v1/entities/"+id,
		strings.NewReader(`{"enabled":false}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/merge-patch+json")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("disable synthetic Entity: HTTP %d", resp.StatusCode)
	}
}

func assertPagedHomeKitInventory(t *testing.T, session *adapter.Session, coreAddr, powerID string) {
	t.Helper()
	// These synthetic pressure sensors fill HTTP pages without adding a mapped role.
	for device := range 4 {
		reg, err := scripted.New(session, []scripted.DeviceSpec{{
			BindingKey: fmt.Sprintf("page-%d", device), Name: "Inventory fixture", Kind: "sensor",
			Entities: homekitPaginationEntities(),
		}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = session.Register(t.Context(), reg.Registrations()[0]); err != nil {
			t.Fatal(err)
		}
	}
	client, err := homekitbridge.NewCoreClient("http://" + coreAddr)
	if err != nil {
		t.Fatal(err)
	}
	inventory, err := client.ReadInventory(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(inventory.Entities) != 201 || inventory.Entities[powerID].Type != "hearth.power/v1" {
		t.Fatalf("bridge did not read all 201 production Core Entities: got %d", len(inventory.Entities))
	}
}

func homekitPaginationEntities() []scripted.EntitySpec {
	entries := make([]scripted.EntitySpec, 0, 50)
	for id := range cap(entries) {
		entries = append(entries, scripted.EntitySpec{
			Key: fmt.Sprintf("pressure-%d", id), Name: "Pressure", Type: "hearth.pressure/v1", Initial: 1013,
			Support: map[string]any{"state": map[string]any{}, "operations": map[string]any{}},
		})
	}
	return entries
}

type homekitJourneyPairing struct {
	Paired    bool   `json:"paired"`
	SetupCode string `json:"setup_code"`
	SetupURI  string `json:"setup_uri"`
}

func hasHomeKitCredential(logs string, pairing homekitJourneyPairing) bool {
	return strings.Contains(logs, pairing.SetupCode) ||
		strings.Contains(logs, strings.ReplaceAll(pairing.SetupCode, "-", "")) ||
		strings.Contains(logs, pairing.SetupURI)
}

func assertHomeKitExposureSurvivedReset(
	t *testing.T, client *http.Client, coreAddr, revision, deviceID string,
) {
	t.Helper()
	after := homekitJourneyInvoke(t, client, coreAddr, revision, "list_accessories", `{}`, "succeeded", "")
	var list homekitJourneyList
	homekitJourneyDecode(t, after.Result, &list)
	if list.AccessoryCount != 1 || len(list.Accessories) != 1 || list.Accessories[0].DeviceID != deviceID ||
		list.Accessories[0].AID != 2 {
		t.Fatal("reset_pairing did not preserve the exposure and its AID")
	}
}

func assertHomeKitListThroughMCP(t *testing.T, coreAddr, revision, deviceID string) {
	t.Helper()
	client := connectAutomationFunctionsMCP(t, coreAddr)
	catalog := decodeNotification[adaptersmcp.FunctionPage](t, automationFunctionsMCP(t, client,
		"list_adapter_functions", fmt.Sprintf(`{"adapter_id":%q}`, homekitJourneyAdapter)))
	var keys []string
	for _, item := range catalog.Items {
		if item.AdapterID != homekitJourneyAdapter || !item.Callable || item.CatalogRevision != revision {
			t.Fatalf("unexpected MCP catalog entry for %s", item.FunctionKey)
		}
		keys = append(keys, item.FunctionKey)
	}
	slices.Sort(keys)
	if !reflect.DeepEqual(
		keys,
		[]string{"expose_device", "list_accessories", "pairing_info", "reset_pairing", "unexpose_device"},
	) {
		t.Fatalf("MCP HomeKit Function keys: %v", keys)
	}
	raw := automationFunctionsMCP(t, client, "invoke_adapter_function",
		fmt.Sprintf(`{"adapter_id":%q,"function_key":"list_accessories","catalog_revision":%q,"arguments":{}}`,
			homekitJourneyAdapter, revision))
	var outcome struct {
		InvocationID string             `json:"invocation_id"`
		Status       string             `json:"status"`
		Result       homekitJourneyList `json:"result"`
	}
	homekitJourneyDecode(t, raw, &outcome)
	if outcome.Status != "succeeded" || outcome.InvocationID == "" || len(outcome.Result.Accessories) != 1 ||
		outcome.Result.Accessories[0].DeviceID != deviceID {
		t.Fatal("MCP Function invocation did not return the exposed Device")
	}
	retained := decodeNotification[adaptersmcp.InvocationDetail](t, automationFunctionsMCP(t, client,
		"get_adapter_function_invocation", fmt.Sprintf(`{"invocation_id":%q}`, outcome.InvocationID)))
	var list homekitJourneyList
	homekitJourneyDecode(t, retained.Result, &list)
	if retained.InvocationID != outcome.InvocationID || retained.AdapterID != homekitJourneyAdapter ||
		retained.FunctionKey != "list_accessories" || retained.CatalogRevision != revision ||
		retained.Status != "succeeded" || retained.CompletedAt == nil || !reflect.DeepEqual(list, outcome.Result) {
		t.Fatal("MCP HomeKit invocation history did not match the completed result")
	}
	history := decodeNotification[adaptersmcp.InvocationPage](t, automationFunctionsMCP(t, client,
		"list_adapter_function_invocations", fmt.Sprintf(`{"adapter_id":%q}`, homekitJourneyAdapter)))
	succeeded := make(map[string]bool)
	for _, entry := range history.Items {
		if entry.AdapterID == homekitJourneyAdapter && entry.CatalogRevision == revision &&
			entry.Status == "succeeded" && entry.CompletedAt != nil {
			succeeded[entry.FunctionKey] = true
		}
	}
	for _, key := range keys {
		if !succeeded[key] {
			t.Fatalf("MCP invocation history is missing a successful %s call", key)
		}
	}
}

func assertHomeKitInventoryJourney(
	t *testing.T,
	client *http.Client,
	coreAddr string,
	revision string,
	binding adapter.Binding,
	powerID string,
) homekitJourneyPairing {
	t.Helper()
	initial := homekitJourneyInvoke(t, client, coreAddr, revision, "list_accessories", `{}`, "succeeded", "")
	var list homekitJourneyList
	homekitJourneyDecode(t, initial.Result, &list)
	if list.Paired || list.AccessoryCount != 0 || list.AccessoryLimit != 149 || len(list.Accessories) != 0 ||
		!list.hasCandidate(binding.DeviceID) {
		t.Fatal("initial list did not contain the unexposed synthetic light")
	}

	pairing := homekitJourneyInvoke(t, client, coreAddr, revision, "pairing_info", `{}`, "succeeded", "")
	var info homekitJourneyPairing
	homekitJourneyDecode(t, pairing.Result, &info)
	if info.Paired || !regexp.MustCompile(`^\d{3}-\d{2}-\d{3}$`).MatchString(info.SetupCode) ||
		!strings.HasPrefix(info.SetupURI, "X-HM://") {
		t.Fatal("unpaired pairing_info did not return a valid setup code and URI")
	}

	args := fmt.Sprintf(`{"device_id":%q}`, binding.DeviceID)
	incompatible := fmt.Sprintf(`{"device_id":%q,"kind":"lock"}`, binding.DeviceID)
	homekitJourneyInvoke(t, client, coreAddr, revision, "expose_device", incompatible,
		"not_executed", "kind_incompatible")
	first := homekitJourneyInvoke(t, client, coreAddr, revision, "expose_device", args, "succeeded", "")
	var accessory homekitJourneyAccessory
	homekitJourneyDecode(t, first.Result, &accessory)
	if accessory.DeviceID != binding.DeviceID || accessory.Kind != "lightbulb" || accessory.AID < 2 ||
		len(
			accessory.Entities,
		) != 1 || accessory.Entities[0].Role != "on" || accessory.Entities[0].EntityID != powerID {
		t.Fatal("expose_device did not return the expected synthetic light allocation")
	}
	firstAID := accessory.AID
	listing := homekitJourneyInvoke(t, client, coreAddr, revision, "list_accessories", `{}`, "succeeded", "")
	homekitJourneyDecode(t, listing.Result, &list)
	if list.AccessoryCount != 1 || len(list.Accessories) != 1 || list.Accessories[0].AID != firstAID {
		t.Fatal("list_accessories did not retain the exposed accessory")
	}
	removed := homekitJourneyInvoke(t, client, coreAddr, revision, "unexpose_device", args, "succeeded", "")
	var removal struct {
		DeviceID string `json:"device_id"`
		Status   string `json:"status"`
	}
	homekitJourneyDecode(t, removed.Result, &removal)
	if removal.DeviceID != binding.DeviceID || removal.Status != "unexposed" {
		t.Fatal("unexpose_device did not remove the synthetic light")
	}
	afterRemoval := homekitJourneyInvoke(t, client, coreAddr, revision, "list_accessories", `{}`, "succeeded", "")
	homekitJourneyDecode(t, afterRemoval.Result, &list)
	if list.AccessoryCount != 0 || len(list.Accessories) != 0 || !list.hasCandidate(binding.DeviceID) {
		t.Fatal("unexposed light did not return to the candidate list")
	}
	again := homekitJourneyInvoke(t, client, coreAddr, revision, "expose_device", args, "succeeded", "")
	homekitJourneyDecode(t, again.Result, &accessory)
	if accessory.DeviceID != binding.DeviceID || accessory.AID != firstAID {
		t.Fatal("re-exposing the light did not restore its AID")
	}
	return info
}

func (list homekitJourneyList) hasCandidate(id string) bool {
	for _, candidate := range list.Candidates {
		if candidate.DeviceID == id {
			return true
		}
	}
	return false
}

func assertHomeKitFunctionAdmission(t *testing.T, client *http.Client, coreAddr, revision string) {
	t.Helper()
	for _, tc := range []struct{ key, invalid string }{
		{"list_accessories", `{"unexpected":true}`},
		{"expose_device", `{}`},
		{"unexpose_device", `{}`},
		{"pairing_info", `{"unexpected":true}`},
		{"reset_pairing", `{}`},
		{"reset_pairing", `{"confirm":"wrong"}`},
	} {
		status, _, requestErr := coretest.Request(t.Context(), client, coreAddr, http.MethodPost,
			"/v1/adapters/"+homekitJourneyAdapter+"/functions/"+tc.key+"/invocations",
			`{"catalog_revision":`+strconv.Quote(revision)+`,"arguments":`+tc.invalid+`}`)
		if requestErr != nil || status != http.StatusUnprocessableEntity {
			t.Fatalf("invalid %s arguments: HTTP %d, error %v", tc.key, status, requestErr)
		}
	}
	// Read history without printing it: pairing_info intentionally retains secrets.
	history := homekitJourneyRequest(t, client, coreAddr, http.MethodGet,
		"/v1/adapters/"+homekitJourneyAdapter+"/function-invocations?function_key=reset_pairing&limit=50", "")
	var resets adaptersapi.InvocationCollectionBody
	homekitJourneyDecode(t, history, &resets)
	if len(resets.Items) != 0 {
		t.Fatal("invalid reset_pairing confirmation was admitted to invocation history")
	}
}

func homekitJourneyCatalog(
	t *testing.T, client *http.Client, coreAddr string, finished <-chan struct{}, runErr *error,
) string {
	t.Helper()
	var revision string
	waitForMatrixCondition(t, 20*time.Second, func() (bool, error) {
		select {
		case <-finished:
			if *runErr == nil {
				return false, errors.New("HomeKit exited before catalog registration")
			}
			return false, fmt.Errorf("HomeKit exited before catalog registration: %w", *runErr)
		default:
		}
		status, raw, err := coretest.Request(t.Context(), client, coreAddr, http.MethodGet,
			"/v1/adapters/"+homekitJourneyAdapter+"/functions?limit=50", "")
		if err != nil {
			return false, err
		}
		if status != http.StatusOK {
			return false, nil
		}
		var page adaptersapi.FunctionCollectionBody
		if err = json.Unmarshal(raw, &page); err != nil {
			return false, err
		}
		revision = completeHomeKitCatalog(page)
		return revision != "", nil
	})
	return revision
}

func completeHomeKitCatalog(page adaptersapi.FunctionCollectionBody) string {
	expected := map[string]bool{
		"list_accessories": true, "expose_device": true, "unexpose_device": true,
		"pairing_info": true, "reset_pairing": true,
	}
	if len(page.Items) != len(expected) {
		return ""
	}
	revision := page.Items[0].CatalogRevision
	for _, item := range page.Items {
		if !expected[item.FunctionKey] || !item.Callable || item.CatalogRevision != revision {
			return ""
		}
		delete(expected, item.FunctionKey)
	}
	return revision
}

func homekitJourneyInvoke(
	t *testing.T, client *http.Client, coreAddr, revision, key, args, status, reason string,
) adaptersapi.InvocationBody {
	t.Helper()
	raw := homekitJourneyRequest(t, client, coreAddr, http.MethodPost,
		"/v1/adapters/"+homekitJourneyAdapter+"/functions/"+key+"/invocations",
		`{"catalog_revision":`+strconv.Quote(revision)+`,"arguments":`+args+`}`)
	var invocation adaptersapi.InvocationBody
	homekitJourneyDecode(t, raw, &invocation)
	if invocation.ID == "" || invocation.AdapterID != homekitJourneyAdapter || invocation.FunctionKey != key ||
		invocation.CatalogRevision != revision || invocation.Status != status || invocation.ReasonCode != reason ||
		invocation.CompletedAt == nil {
		t.Fatalf(
			"%s invocation outcome = %s/%s, want %s/%s",
			key,
			invocation.Status,
			invocation.ReasonCode,
			status,
			reason,
		)
	}
	var retained adaptersapi.InvocationBody
	homekitJourneyDecode(t, homekitJourneyRequest(t, client, coreAddr, http.MethodGet,
		"/v1/adapter-function-invocations/"+invocation.ID, ""), &retained)
	if !reflect.DeepEqual(invocation, retained) {
		t.Fatalf("%s invocation differs from retained history", key)
	}
	var page adaptersapi.InvocationCollectionBody
	homekitJourneyDecode(t, homekitJourneyRequest(t, client, coreAddr, http.MethodGet,
		"/v1/adapters/"+homekitJourneyAdapter+"/function-invocations?function_key="+key+"&limit=50", ""), &page)
	found := false
	for _, entry := range page.Items {
		if entry.ID == invocation.ID && reflect.DeepEqual(entry, invocation) {
			found = true
		}
	}
	if !found {
		t.Fatalf("%s invocation missing from retained history collection", key)
	}
	return invocation
}

func homekitJourneyRequest(t *testing.T, client *http.Client, coreAddr, method, path, body string) []byte {
	t.Helper()
	status, raw, err := coretest.Request(t.Context(), client, coreAddr, method, path, body)
	if err != nil || status != http.StatusOK {
		t.Fatalf("%s %s: HTTP %d, error %v", method, path, status, err)
	}
	return raw
}

func homekitJourneyDecode(t *testing.T, raw []byte, value any) {
	t.Helper()
	if err := json.Unmarshal(raw, value); err != nil {
		t.Fatalf("invalid HomeKit journey response JSON: %v", err)
	}
}
