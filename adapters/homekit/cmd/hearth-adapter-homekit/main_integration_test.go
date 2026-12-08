//go:build integration

package main_test

import (
	"fmt"
	"testing"

	"github.com/mholtzscher/hearth/internal/processkit/cmdtest"
)

func TestHomeKitExecutableCancelsDuringStartup(t *testing.T) {
	t.Parallel()
	binary := cmdtest.Build(t, ".")
	config := fmt.Sprintf(
		"adapter_id: homekit-test\nnats_url: %q\ncore_url: %q\ndata_dir: %q\n",
		cmdtest.StartProcessNATS(t), "http://127.0.0.1:8081", t.TempDir(),
	)
	cmdtest.CheckStartupCancellation(t, binary, config, "hearth-adapter-homekit")
}
