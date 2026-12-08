//go:build integration

package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const fixtureModule = "fixtureexec.test"

// TestGeneratedCodeConformance materializes the fixture matrix in an isolated module
// with a local replace to this repository, generates all outputs, and runs
// the generated tests in a bounded offline subprocess as part of the integration
// suite.
func TestGeneratedCodeConformance(t *testing.T) {
	t.Parallel()
	root := repoRoot(t)
	temporary := t.TempDir()

	writeFixtureModule(t, root, temporary)
	if err := generateRoot(temporary, false); err != nil {
		t.Fatal(err)
	}
	tidyFixtureModule(t, temporary)
	runFixtureTests(t, temporary)
}

func writeFixtureModule(t *testing.T, root, temporary string) {
	t.Helper()
	goVersion := readGoVersion(t, root)
	writeFile(t, filepath.Join(temporary, "go.mod"), fmt.Sprintf(
		"module %s\n\ngo %s\n\nrequire github.com/mholtzscher/hearth/sdk v0.0.0\n\nreplace github.com/mholtzscher/hearth/sdk => %s\n",
		fixtureModule,
		goVersion,
		filepath.Join(root, "sdk"),
	))
	copyDir(
		t,
		filepath.Join(root, "internal", "cmd", "entitytypegen", "testdata", "fixtures"),
		filepath.Join(temporary, "sdk", "entitytypes"),
	)
	copyFile(
		t,
		filepath.Join(root, "sdk", "entitytypes", "entitytype-manifest.schema.json"),
		filepath.Join(temporary, "sdk", "entitytypes", "entitytype-manifest.schema.json"),
	)
	// Generated codecs and catalog State fields validate against the authored
	// annotation schema, so the fixture module carries the SDK copy.
	copyFile(
		t,
		filepath.Join(root, "sdk", "entitytypes", "state-field-annotations.schema.json"),
		filepath.Join(temporary, "sdk", "entitytypes", "state-field-annotations.schema.json"),
	)
	// Catalog behavior is a runtime copy of production code, so fixture
	// execution tracks it exactly; only the plain model types are scaffolded.
	copyFile(
		t,
		filepath.Join(root, "internal", "modules", "devices", "catalog.go"),
		filepath.Join(temporary, "internal", "modules", "devices", "catalog.go"),
	)
	copyFile(
		t,
		filepath.Join(root, "internal", "modules", "devices", "state_field.go"),
		filepath.Join(temporary, "internal", "modules", "devices", "state_field.go"),
	)
	copyFile(
		t,
		filepath.Join(root, "internal", "cmd", "entitytypegen", "testdata", "fixturemodule", "devices_model.go"),
		filepath.Join(temporary, "internal", "modules", "devices", "model.go"),
	)
	// Generated entity-type contract tests import the SDK-internal runner,
	// while generated facade and Core catalog tests import the public helper.
	// The fixture module carries both copies so it exercises the rendered
	// imports exactly as the real module does. Both depend only on the standard
	// library, keeping offline module preparation intact.
	copyDir(
		t,
		filepath.Join(root, "sdk", "internal", "entitytypetest"),
		filepath.Join(temporary, "sdk", "internal", "entitytypetest"),
	)
	copyDir(
		t,
		filepath.Join(root, "sdk", "entitytypetest"),
		filepath.Join(temporary, "sdk", "entitytypetest"),
	)
	// Generated facade tests also import sdk/adapter/adaptertest, which the
	// replace directive resolves to this repository like sdk/adapter itself.
}

func readGoVersion(t *testing.T, root string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(raw)) {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == "go" {
			return fields[1]
		}
	}
	t.Fatal("go.mod has no go directive")
	return ""
}

func tidyFixtureModule(t *testing.T, temporary string) {
	t.Helper()
	// Ordinary module preparation; the test run itself stays offline.
	command := exec.Command("go", "mod", "tidy")
	command.Dir = temporary
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("go mod tidy: %v\n%s", err, output)
	}
}

func runFixtureTests(t *testing.T, temporary string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), fixtureTimeout())
	defer cancel()
	command := exec.CommandContext(
		ctx,
		"go",
		"test",
		"-count=1",
		"-timeout=90s",
		"./sdk/entitytypes/...",
		"./sdk/adapter/...",
		"./internal/modules/devices/...",
	)
	command.Dir = temporary
	command.Env = append(os.Environ(), "GOPROXY=off")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("fixture tests: %v\n%s", err, output)
	}
	t.Logf("fixture tests:\n%s", output)
}

func fixtureTimeout() time.Duration { return 4 * time.Minute }
