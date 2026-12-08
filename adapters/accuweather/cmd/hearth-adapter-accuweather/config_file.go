package main

import (
	"errors"
	"fmt"
	"io"
	"os"

	"gopkg.in/yaml.v3"

	"github.com/mholtzscher/hearth/adapters/accuweather/app"
)

// invalidConfig classifies one static validation failure for the configuration
// at path. Error keeps the path for direct callers; process records publish only
// their fixed error code.
func invalidConfig(path string, err error) error {
	return fmt.Errorf("validate config %q: %w", path, err)
}

// loadConfigFile decodes one YAML document. A missing implicit default is
// optional; an explicitly selected path must exist. Errors never expose paths
// or configuration values.
func loadConfigFile(path string, explicit bool) (accuweather.Config, error) {
	var destination accuweather.Config
	file, err := os.Open(path)
	if err != nil {
		if !explicit && errors.Is(err, os.ErrNotExist) {
			return destination, nil
		}
		return accuweather.Config{}, errors.New("configuration file could not be read")
	}
	defer file.Close()
	decoder := yaml.NewDecoder(file)
	if decodeErr := decoder.Decode(&destination); decodeErr != nil && !errors.Is(decodeErr, io.EOF) {
		return accuweather.Config{}, errors.New("configuration file contains invalid YAML")
	}
	var extra any
	if decodeErr := decoder.Decode(&extra); !errors.Is(decodeErr, io.EOF) {
		return accuweather.Config{}, errors.New("configuration file must contain a single YAML document")
	}
	return destination, nil
}
