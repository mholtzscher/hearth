//go:build integration

package ecowitt_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
)

//nolint:paralleltest // Shared Mosquitto sidecar uses one station topic and fixed MQTT client IDs.
func TestBloodEcowittRejectsConfigBeforeClaim(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	j := newStationJourney(ctx, t)
	t.Run("interval", func(t *testing.T) {
		invalid := *j
		invalid.config.Station.UploadIntervalSeconds = stationInterval - 1
		invalid.assertConfigFailure(ctx, t, "config_invalid")
	})
	t.Run("zero passkey", func(t *testing.T) {
		if err := os.WriteFile(j.config.Station.PasskeyFile, []byte(zeroPasskey+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		j.assertConfigFailure(ctx, t, "passkey_unavailable")
	})
}

func (j *stationJourney) assertConfigFailure(ctx context.Context, t *testing.T, code string) {
	t.Helper()
	output, err := j.startNative(t).Wait(t)
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() <= 0 ||
		diagnosticCount(output, "event=process.failed", "stage=config", "error_code="+code) == 0 {
		t.Errorf("expected nonzero exit and process.failed stage=config error_code=%s", code)
	}
	if _, err = j.core.GetAdapter(ctx, processAdapterID); !errors.Is(err, adapters.ErrAdapterNotFound) {
		t.Errorf("invalid configuration: expected no Core claim, got %v", err)
	}
}
