package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadConfigFile(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		body     string
		explicit bool
		missing  bool
		wantID   string
		wantErr  string
	}{
		{name: "missing implicit", missing: true},
		{name: "missing explicit", missing: true, explicit: true, wantErr: "configuration file could not be read"},
		{name: "empty", explicit: true},
		{name: "unknown keys", body: "unknown: ignored\nadapter_id: homekit\n", explicit: true, wantID: "homekit"},
		{
			name: "invalid", body: "adapter_id: [secret-value\n", explicit: true,
			wantErr: "configuration file contains invalid YAML",
		},
		{
			name: "multiple documents", body: "adapter_id: homekit\n---\nadapter_id: next\n", explicit: true,
			wantErr: "configuration file must contain a single YAML document",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "sensitive-path.yaml")
			if !test.missing {
				require.NoError(t, os.WriteFile(path, []byte(test.body), 0o600))
			}
			config, err := loadConfigFile(path, test.explicit)
			if test.wantErr != "" {
				require.EqualError(t, err, test.wantErr)
			} else {
				require.NoError(t, err)
				assert.Equal(t, test.wantID, config.AdapterID)
			}
			if err != nil {
				assert.NotContains(t, err.Error(), path)
				assert.NotContains(t, err.Error(), "secret-value")
			}
		})
	}
}

func TestConfigFailureReasonIsPathFree(t *testing.T) {
	t.Parallel()
	underlying := errors.New("nats_url must be an absolute nats:// URL")
	err := invalidConfig("/etc/hearth/homekit.yaml", underlying)
	require.ErrorContains(t, err, "/etc/hearth/homekit.yaml")
	require.ErrorIs(t, err, underlying)
	var invalid *invalidConfigError
	require.ErrorAs(t, err, &invalid)
	assert.Equal(t, "/etc/hearth/homekit.yaml", invalid.path)

	reason := configFailureReason(err)
	assert.Equal(t, underlying.Error(), reason)
	assert.NotContains(t, reason, "/etc/hearth/homekit.yaml")

	unreported := configFailureReason(errors.New("yaml: unmarshal errors: cannot unmarshal super-secret"))
	assert.Equal(t, unreadableConfigReason, unreported)
	assert.NotContains(t, unreported, "super-secret")
}
