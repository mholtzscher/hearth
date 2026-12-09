//go:build integration

package main_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/adapters/homekit/internal/natsfixture"
)

const executableShutdownTimeout = 10 * time.Second

func TestHomeKitExecutableCancelsDuringStartup(t *testing.T) {
	t.Parallel()
	binary := filepath.Join(t.TempDir(), "hearth-adapter-homekit")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", binary, ".")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build HomeKit executable: %v\n%s", err, output)
	}
	natsURL := natsfixture.StartServer(t).ClientURL()
	configPath := filepath.Join(t.TempDir(), "config.yaml")
	config := fmt.Sprintf("adapter_id: homekit-test\nnats_url: %q\ncore_url: %q\ndata_dir: %q\n",
		natsURL, "http://127.0.0.1:8081", t.TempDir())
	if err := os.WriteFile(configPath, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), executableShutdownTimeout)
	defer cancel()
	command := exec.CommandContext(ctx, binary,
		"--config", configPath, "--log-level", "info", "--log-format", "json")
	output := &startupOutput{ready: make(chan struct{})}
	command.Stderr = output
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	finished := make(chan error, 1)
	go func() { finished <- command.Wait() }()
	joined := false
	defer func() {
		cancel()
		if !joined {
			if err := <-finished; err != nil {
				t.Logf("hearth-adapter-homekit exited during cleanup: %v", err)
			}
		}
	}()

	select {
	case <-output.ready:
	case err := <-finished:
		joined = true
		t.Fatalf("HomeKit executable exited before configuration loaded: %v\n%s", err, output.buffer.String())
	case <-ctx.Done():
		t.Fatal("HomeKit executable did not load configuration before timeout")
	}
	if err := command.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	err := <-finished
	joined = true
	if err != nil {
		t.Fatalf("HomeKit executable failed after startup cancellation: %v\n%s", err, output.buffer.String())
	}

	records := decodeExecutableRecords(t, output.buffer.String())
	if failed := findExecutableEvent(records, "process.failed"); failed != nil {
		t.Fatalf("HomeKit executable reported failure on startup cancellation: %#v", failed)
	}
	stopped := findExecutableEvent(records, "process.stopped")
	if stopped == nil {
		t.Fatalf("HomeKit executable lacks process.stopped:\n%s", output.buffer.String())
	}
	requireExecutableField(t, stopped, "app", "hearth-adapter-homekit")
	requireExecutableField(t, stopped, "component", "process")
}

// startupOutput captures stderr until configuration has loaded. The buffer is
// read only after command.Wait has joined the copying goroutine.
type startupOutput struct {
	buffer bytes.Buffer
	ready  chan struct{}
	once   sync.Once
}

func (output *startupOutput) Write(data []byte) (int, error) {
	written, err := output.buffer.Write(data)
	if bytes.Contains(output.buffer.Bytes(), []byte(`"event":"process.config_loaded"`)) {
		output.once.Do(func() { close(output.ready) })
	}
	return written, err
}

func decodeExecutableRecords(t *testing.T, output string) []map[string]any {
	t.Helper()
	var records []map[string]any
	for line := range strings.SplitSeq(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("HomeKit executable stderr line is not JSON: %q", line)
		}
		records = append(records, record)
	}
	if len(records) == 0 {
		t.Fatal("HomeKit executable produced no structured records")
	}
	return records
}

func findExecutableEvent(records []map[string]any, event string) map[string]any {
	for _, record := range records {
		if record["event"] == event {
			return record
		}
	}
	return nil
}

func requireExecutableField(t *testing.T, record map[string]any, key, want string) {
	t.Helper()
	value, ok := record[key].(string)
	if !ok || value != want {
		t.Fatalf("record field %q = %#v, want %q (record: %#v)", key, record[key], want, record)
	}
}
