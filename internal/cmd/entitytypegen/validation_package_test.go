package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeValidationPackageFixture adds a validation_package to the minimal
// fixture, with the invalid_supports example a validating type must carry.
func writeValidationPackageFixture(t *testing.T) (string, string) {
	t.Helper()
	directory, manifestPath := writeMinimalEntityTypeFixture(t, "examplev1")
	if err := os.MkdirAll(filepath.Join(filepath.Dir(directory), "examplecheck"), 0o755); err != nil {
		t.Fatal(err)
	}
	patchManifestTopLevel(t, manifestPath, "validation_package", "examplecheck")
	writeJSON(t, filepath.Join(directory, "examples.json"), map[string]any{
		"cases": []any{map[string]any{
			"name": "minimal", "support": map[string]any{"state": map[string]any{}, "operations": map[string]any{}},
			"states": []any{
				map[string]any{"value": true, "valid": true},
				map[string]any{"value": 1, "valid": false},
			},
			"operations": map[string]any{},
		}},
		"invalid_supports": []any{map[string]any{"state": map[string]any{}, "operations": map[string]any{}}},
	})
	return directory, manifestPath
}

// TestValidationPackageRunsAfterGeneratedRules pins the hook's contract: the
// generated validators import the package and call it last, once the
// generated rules have checked everything they can express.
func TestValidationPackageRunsAfterGeneratedRules(t *testing.T) {
	t.Parallel()
	_, manifestPath := writeValidationPackageFixture(t)
	model, err := loadModel(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if model.ValidationPackage != "example.test/sdk/entitytypes/examplecheck" {
		t.Fatalf("validation package = %q", model.ValidationPackage)
	}
	text := string(renderBehavior(model).content)
	for _, want := range []string{
		`"example.test/sdk/entitytypes/examplecheck"`,
		"if err := examplecheck.ValidateState(support, state); err != nil { return err }\n\treturn nil\n}",
		"if err := examplecheck.ValidateSupport(support); err != nil { return err }\n\treturn nil\n}",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("behavior omits %q:\n%s", want, text)
		}
	}
}

func TestValidationPackageRejectsAuthoringMistakes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		mutate  func(t *testing.T, directory, manifestPath string)
		wantErr string
	}{
		{
			name: "missing package",
			mutate: func(t *testing.T, _, manifestPath string) {
				t.Helper()
				patchManifestTopLevel(t, manifestPath, "validation_package", "nowhere")
			},
			wantErr: `validation_package "nowhere" has no directory sdk/entitytypes/nowhere`,
		},
		{
			name: "package is an Entity type",
			mutate: func(t *testing.T, _, manifestPath string) {
				t.Helper()
				patchManifestTopLevel(t, manifestPath, "validation_package", "examplev1")
			},
			wantErr: `validation_package "examplev1" is an Entity type`,
		},
		{
			name: "no invalid_supports examples",
			mutate: func(t *testing.T, directory, _ string) {
				t.Helper()
				writeJSON(t, filepath.Join(directory, "examples.json"), map[string]any{
					"cases": []any{map[string]any{
						"name":    "minimal",
						"support": map[string]any{"state": map[string]any{}, "operations": map[string]any{}},
						"states": []any{
							map[string]any{"value": true, "valid": true},
							map[string]any{"value": 1, "valid": false},
						},
						"operations": map[string]any{},
					}},
				})
			},
			wantErr: "requires invalid_supports",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			directory, manifestPath := writeValidationPackageFixture(t)
			test.mutate(t, directory, manifestPath)
			_, err := loadModel(manifestPath)
			if err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("error = %v, want it to mention %q", err, test.wantErr)
			}
		})
	}
}
