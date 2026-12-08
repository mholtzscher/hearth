package main

import (
	"errors"
	"fmt"
	"io"
	"os"

	"gopkg.in/yaml.v3"

	"github.com/mholtzscher/hearth/adapters/homekit/app"
)

const unreadableConfigReason = "configuration could not be read or decoded"

// invalidConfigError reports a configuration that was read successfully but
// failed static validation. Reason names the offending field without repeating
// the configuration path or a configured value, so process records can publish
// it; Error keeps the path for direct callers.
type invalidConfigError struct {
	path   string
	reason string
	err    error
}

// invalidConfig classifies one static validation failure for the configuration
// at path.
func invalidConfig(path string, err error) error {
	return &invalidConfigError{path: path, reason: err.Error(), err: err}
}

func (err *invalidConfigError) Error() string {
	return fmt.Sprintf("validate config %q: %s", err.path, err.reason)
}

// Unwrap returns the underlying validation failure so [errors.Is] and
// [errors.As] keep matching it.
func (err *invalidConfigError) Unwrap() error { return err.err }

// configFailureReason returns the safe classification of one configuration
// failure for a process record: the path-free validation reason when the
// configuration was read but is semantically invalid, and a fixed unreadable
// classification otherwise. A decode failure stays unreported because its text
// can echo a configured value.
func configFailureReason(err error) string {
	invalid, ok := errors.AsType[*invalidConfigError](err)
	if !ok {
		return unreadableConfigReason
	}
	return invalid.reason
}

// loadConfigFile decodes one YAML document. A missing implicit default is
// optional; an explicitly selected path must exist. Errors never expose paths
// or configuration values.
func loadConfigFile(path string, explicit bool) (homekit.Config, error) {
	var destination homekit.Config
	file, err := os.Open(path)
	if err != nil {
		if !explicit && errors.Is(err, os.ErrNotExist) {
			return destination, nil
		}
		return homekit.Config{}, errors.New("configuration file could not be read")
	}
	defer file.Close()
	decoder := yaml.NewDecoder(file)
	if decodeErr := decoder.Decode(&destination); decodeErr != nil && !errors.Is(decodeErr, io.EOF) {
		return homekit.Config{}, errors.New("configuration file contains invalid YAML")
	}
	var extra any
	if decodeErr := decoder.Decode(&extra); !errors.Is(decodeErr, io.EOF) {
		return homekit.Config{}, errors.New("configuration file must contain a single YAML document")
	}
	return destination, nil
}
