//go:build integration

package ecowitt_test

import (
	"context"
	"database/sql"
	"log/slog"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	paho "github.com/eclipse/paho.mqtt.golang"
	natsserver "github.com/nats-io/nats-server/v2/server"
	"gopkg.in/yaml.v3"

	ecowittapp "github.com/mholtzscher/hearth/adapters/ecowitt/app"
	"github.com/mholtzscher/hearth/internal/modules/adapters"
	"github.com/mholtzscher/hearth/internal/modules/devices"
	"github.com/mholtzscher/hearth/internal/platform/mosquitto/mosquittotest"
	"github.com/mholtzscher/hearth/tests/journeys/internal/bloodtest"
)

const (
	stationInterval = 8
	zeroPasskey     = "00000000000000000000000000000000"
	wrongPasskey    = "fedcba9876543210fedcba9876543210"
)

func ecowittBroker(t *testing.T) string {
	t.Helper()
	if url, ok := os.LookupEnv("HEARTH_BLOOD_MQTT_URL"); ok {
		if url != "tcp://127.0.0.1:1883" {
			t.Fatal("expected isolated loopback Mosquitto sidecar")
		}
		return url
	}
	return mosquittotest.StartMosquitto(t).URL()
}

type stationJourney struct {
	account   *natsserver.Account
	binary    string
	config    ecowittapp.Config
	core      *testCoreService
	db        *sql.DB
	proxy     *brokerProxy
	publisher paho.Client
}

func newStationJourney(ctx context.Context, t *testing.T) *stationJourney {
	t.Helper()
	binary := bloodtest.Binary(t, "HEARTH_BLOOD_ECOWITT")
	broker := ecowittBroker(t)
	proxy := startBrokerProxy(t, broker)
	server := startTestNATSServer(t)
	core, db := startProcessCore(ctx, t, server.ClientURL())
	return &stationJourney{
		account: server.GlobalAccount(),
		binary:  binary, core: core, db: db, proxy: proxy,
		publisher: connectMQTTClient(t, broker, "ecowitt-blood-publisher"),
		config: ecowittapp.Config{
			AdapterID: processAdapterID, NATSURL: server.ClientURL(),
			MQTT: ecowittapp.MQTTConfig{URL: proxy.URL(), Topic: processTopic},
			Station: ecowittapp.StationConfig{
				GatewayName: "Weather Station Gateway", OutdoorArrayName: "Outdoor Weather Array",
				PasskeyFile: writeProcessPasskey(t), UploadIntervalSeconds: stationInterval,
			},
		},
	}
}

func (j *stationJourney) startNative(t *testing.T) *bloodtest.Process {
	t.Helper()
	raw, err := yaml.Marshal(j.config)
	if err != nil {
		t.Fatal(err)
	}
	process := bloodtest.StartBrokerOnly(t, j.binary, string(raw))
	t.Cleanup(func() {
		process.Stop(t)
		output, _ := process.Wait(t)
		for _, private := range []string{
			processTopic, processPasskeyHex, wrongPasskey, zeroPasskey, j.config.Station.PasskeyFile, "stationtype=GW2000",
		} {
			if strings.Contains(output, private) {
				t.Error("native adapter disclosed station data in diagnostics")
				break
			}
		}
	})
	return process
}

func (j *stationJourney) assertReleased(ctx context.Context, t *testing.T) {
	t.Helper()
	instance, err := j.core.GetAdapter(ctx, processAdapterID)
	if err != nil {
		t.Fatal(err)
	}
	if instance.Health.Status != adapters.AdapterHealthUnhealthy ||
		instance.Health.Runtime == nil || instance.Health.Runtime.Status != "offline" {
		t.Fatal("adapter exited without releasing its session")
	}
	assertEntitiesEffectivelyUnavailable(ctx, t, j.core)
}

func (j *stationJourney) runGo(ctx context.Context, t *testing.T, payload []byte, count int) []devices.EntityWithState {
	t.Helper()
	run, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() {
		defer close(done)
		done <- ecowittapp.Run(run, j.config, slog.New(slog.DiscardHandler))
	}()
	defer func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("Go adapter cleanup timed out")
		}
	}()
	observed := j.completeReport(ctx, t, done, payload, count)
	assertAdapterRuntime(ctx, t, j.core)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Go adapter did not stop")
	}
	j.assertReleased(ctx, t)
	return observed
}

// Availability can recover before JetStream commits the new observations.
// Require fresh evidence for every ID before reading the projected values.
func (j *stationJourney) completeReport(
	ctx context.Context, t *testing.T, done <-chan error, payload []byte, count int,
) []devices.EntityWithState {
	t.Helper()
	available := waitForLiveObservations(ctx, t, j.core, done, j.publisher, payload)
	for _, item := range available {
		waitForObservationCount(ctx, t, j.db, item.Entity.ID, count)
	}
	observed := waitForEntities(ctx, t, j.core, done)
	assertDeviceSlots(ctx, t, j.core)
	assertProjectedValues(t, observed)
	waitForHealth(ctx, t, j.core, adapters.AdapterHealthHealthy, "")
	return observed
}

// Match whole fields in a single text diagnostic, independent of field order.
func diagnosticCount(output string, fields ...string) int {
	count := 0
	for line := range strings.Lines(output) {
		tokens := strings.Fields(line)
		if !slices.ContainsFunc(fields, func(field string) bool { return !slices.Contains(tokens, field) }) {
			count++
		}
	}
	return count
}

func (j *stationJourney) assertIgnoredBeforeLive(
	ctx context.Context, t *testing.T, process *bloodtest.Process, code string,
) {
	t.Helper()
	deadline, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if !process.WaitForOutput(deadline, func(output string) bool {
		return diagnosticCount(output, "event=adapter.report_ignored", "error_code="+code) > 0
	}) {
		t.Fatalf("missing adapter.report_ignored error_code=%s before exit or deadline", code)
	}
	registered := waitForEntities(ctx, t, j.core, nil)
	assertRetainedAndHealthUnknown(ctx, t, j.core, registered)
	for _, item := range registered {
		if item.Availability.Status != devices.EntityAvailabilityUnknown ||
			observationCount(ctx, t, j.db, item.Entity.ID) != 0 {
			t.Fatalf("%s changed availability or recorded an observation for %s", item.Entity.Name, code)
		}
	}
}
