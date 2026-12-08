package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadConfigFileMissingImplicitIsOptional(t *testing.T) {
	t.Parallel()
	config, err := loadConfigFile(filepath.Join(t.TempDir(), "missing.yaml"), false)
	if err != nil || config.AdapterID != "" {
		t.Fatalf("config = %+v, error = %v", config, err)
	}
}

func TestLoadConfigFileRedactsUnreadableAndInvalidDocuments(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, body, want  string
		explicit, missing bool
	}{
		{name: "missing explicit", explicit: true, missing: true, want: "configuration file could not be read"},
		{name: "valid", body: "unknown: ignored\nadapter_id: weather\n", explicit: true},
		{name: "invalid", body: "adapter_id: [secret-value\n", explicit: true,
			want: "configuration file contains invalid YAML"},
		{name: "multiple", body: "adapter_id: weather\n---\nadapter_id: next\n", explicit: true,
			want: "configuration file must contain a single YAML document"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "sensitive-path.yaml")
			if !test.missing {
				if err := os.WriteFile(path, []byte(test.body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			config, err := loadConfigFile(path, test.explicit)
			requireConfigFileError(t, err, test.want, path)
			if err == nil && test.name == "valid" && config.AdapterID != "weather" {
				t.Fatalf("adapter_id = %q, want weather", config.AdapterID)
			}
		})
	}
}

func requireConfigFileError(t *testing.T, err error, want, path string) {
	t.Helper()
	if want == "" {
		if err != nil {
			t.Fatalf("error = %v, want nil", err)
		}
		return
	}
	if err == nil || err.Error() != want {
		t.Fatalf("error = %v, want %q", err, want)
	}
	if strings.Contains(err.Error(), path) || strings.Contains(err.Error(), "secret-value") {
		t.Fatalf("error leaked the path or a value: %v", err)
	}
}
