//go:build integration

package ecowitt_test

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// TestBloodEcowittRollback keeps one Core database through Go, two native
// sessions and a Go rollback. Each session must write to the original IDs.
//
//nolint:paralleltest // Shared Mosquitto sidecar uses one station topic and fixed MQTT client IDs.
func TestBloodEcowittRollback(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	j := newStationJourney(ctx, t)
	initial := j.runGo(ctx, t, payloadAt(t, "14%3A30%3A00"), 1)
	for i, stamp := range []string{"14%3A30%3A08", "14%3A30%3A16"} {
		process := j.startNative(t)
		current := j.completeReport(ctx, t, nil, payloadAt(t, stamp), i+2)
		assertSameStation(t, initial, current)
		process.Stop(t)
		j.assertReleased(ctx, t)
	}
	final := j.runGo(ctx, t, payloadAt(t, "14%3A30%3A24"), 4)
	assertSameStation(t, initial, final)
}

func assertSameStation(t *testing.T, initial, current []devices.EntityWithState) {
	t.Helper()
	for _, original := range initial {
		want := original.Entity
		got := entityNamed(t, current, want.Name).Entity
		if got.ID != want.ID || got.DeviceID != want.DeviceID ||
			got.TypeID != want.TypeID || !bytes.Equal(got.Support, want.Support) {
			t.Errorf("%s changed registration: got %+v, want %+v", want.Name, got, want)
		}
	}
}

//nolint:paralleltest // Shared Mosquitto sidecar uses one station topic and fixed MQTT client IDs.
func TestBloodEcowittStationEvidence(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 80*time.Second)
	defer cancel()
	j := newStationJourney(ctx, t)
	publishMQTT(t, j.publisher, true, payloadAt(t, "14%3A29%3A00"))
	defer publishMQTT(t, j.publisher, true, []byte{})
	process := j.startNative(t)
	j.assertIgnoredBeforeLive(ctx, t, process, "retained_report")
	const oversizedBytes = 65_537
	oversized := append(payloadAt(t, "14%3A29%3A30"), "&padding="...)
	oversized = append(oversized, bytes.Repeat([]byte("x"), oversizedBytes-len(oversized))...)
	publishMQTT(t, j.publisher, false, oversized)
	j.assertIgnoredBeforeLive(ctx, t, process, "report_too_large")
	first := payloadAt(t, "14%3A30%3A00")
	j.completeReport(ctx, t, nil, first, 1)

	// The next complete report is an ordered barrier for the duplicate,
	// wrong station and malformed form on this same MQTT connection.
	publishMQTT(t, j.publisher, false, first)
	bad := bytes.Replace(payloadAt(t, "14%3A30%3A02"), []byte(processPasskeyHex), []byte(wrongPasskey), 1)
	publishMQTT(t, j.publisher, false, bad)
	publishMQTT(t, j.publisher, false, append(payloadAt(t, "14%3A30%3A04"), "&broken=%zz"...))
	earliestStale := time.Now().Add(3 * stationInterval * time.Second)
	fresh := j.completeReport(ctx, t, nil, payloadAt(t, "14%3A30%3A08"), 2)
	j.checkFreshness(ctx, t, fresh, earliestStale)

	waitForRecovery(ctx, t, j.core, j.publisher, payloadAt(t, "14%3A31%3A00"))
	j.waitForRecoveredEvidence(ctx, t, fresh, 4)
	j.proxy.pause()
	waitForHealth(ctx, t, j.core, adapters.AdapterHealthUnhealthy, "hearth.external_system_unavailable")
	assertEntitiesEffectivelyUnavailable(ctx, t, j.core)
	j.proxy.resume()
	waitForRecovery(ctx, t, j.core, j.publisher, payloadAt(t, "14%3A31%3A08"))
	j.waitForRecoveredEvidence(ctx, t, fresh, 5)
	process.Stop(t)
	output, _ := process.Wait(t)
	if got := diagnosticCount(output, "event=adapter.report_ignored", "error_code=report_too_large"); got != 1 {
		t.Errorf("oversized report rejections = %d, want 1", got)
	}
	j.assertReleased(ctx, t)
}

// Only the outdoor temperature missed the partial report.
func (j *stationJourney) waitForRecoveredEvidence(
	ctx context.Context, t *testing.T, fresh []devices.EntityWithState, reports int,
) {
	t.Helper()
	for _, item := range fresh {
		want := reports
		if item.Entity.Name == "Outdoor Temperature" {
			want--
		}
		waitForObservationCount(ctx, t, j.db, item.Entity.ID, want)
	}
}

func (j *stationJourney) checkFreshness(
	ctx context.Context, t *testing.T, fresh []devices.EntityWithState, earliestStale time.Time,
) {
	t.Helper()
	outdoor := entityNamed(t, fresh, "Outdoor Temperature")
	indoor := entityNamed(t, fresh, "Indoor Temperature")
	// Schedule one station upload at its configured cadence. This separates
	// the outdoor measurement deadline from the station silence deadline.
	select {
	case <-time.After(stationInterval * time.Second):
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	partial := bytes.Replace(payloadAt(t, "14%3A30%3A16"), []byte("&tempf=65.84"), []byte("&tempf=invalid"), 1)
	earliestSilent := time.Now().Add(3 * stationInterval * time.Second)
	publishMQTT(t, j.publisher, false, partial)
	waitForObservationCount(ctx, t, j.db, indoor.Entity.ID, 3)
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		current, err := j.core.GetEntity(ctx, outdoor.Entity.ID)
		if err != nil {
			t.Fatal(err)
		}
		if current.Availability.Status == devices.EntityAvailabilityUnavailable {
			if time.Now().Before(earliestStale) {
				t.Fatal("outdoor temperature expired before three upload intervals")
			}
			if current.Availability.Reason == nil ||
				current.Availability.Reason.Code != "adapter.hearth-adapter-ecowitt.measurement_stale" ||
				current.State == nil || current.State.ObservationID != outdoor.State.ObservationID {
				t.Fatal("invalid outdoor reading changed state or did not become measurement_stale")
			}
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("outdoor temperature never became stale")
		case <-ticker.C:
		}
	}
	current, err := j.core.GetEntity(ctx, indoor.Entity.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Availability.Status != devices.EntityAvailabilityAvailable {
		t.Fatal("partial report did not keep indoor temperature available")
	}
	waitForHealth(ctx, t, j.core, adapters.AdapterHealthUnhealthy, "adapter.hearth-adapter-ecowitt.station_silent")
	if time.Now().Before(earliestSilent) {
		t.Fatal("station declared silent before three upload intervals")
	}
	assertEntitiesEffectivelyUnavailable(ctx, t, j.core)
}
