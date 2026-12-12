//go:build integration

package esphome_test

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mholtzscher/hearth/internal/process/cmdtest"
)

// TestExampleCLIStartup runs the shipped CLI against the shipped example. The
// deployment secret is replaced with a temporary key, while the NATS URL comes
// from the environment so the real configuration precedence is exercised.
func TestExampleCLIStartup(t *testing.T) {
	example, err := os.ReadFile(exampleConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(t.TempDir(), "key")
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	if err = os.WriteFile(keyPath, []byte(key), 0o600); err != nil {
		t.Fatal(err)
	}
	contents := strings.Replace(string(example), "/run/secrets/esphome/freezer", keyPath, 1)
	t.Setenv("HEARTH_ADAPTER_ESPHOME_NATS_URL", cmdtest.StartProcessNATS(t))
	binary := cmdtest.Build(t, "../../../adapters/esphome/cmd/hearth-adapter-esphome")
	cmdtest.CheckStartupCancellation(t, binary, contents, "hearth-adapter-esphome")
}
