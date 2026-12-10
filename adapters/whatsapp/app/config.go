// Package whatsapp assembles the session-backed hearth-adapter-whatsapp notification process.
package whatsapp

import (
	"errors"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	whatsappadapter "github.com/mholtzscher/hearth/adapters/whatsapp/provider"
	platformconfig "github.com/mholtzscher/hearth/internal/processkit/config"
)

type DestinationConfig struct {
	Key  string `yaml:"key"`
	Name string `yaml:"name"`
}

type Config struct {
	AdapterID   string            `yaml:"adapter_id"`
	NATSURL     string            `yaml:"nats_url"`
	RecipientID string            `yaml:"recipient_id"`
	TokenFile   string            `yaml:"token_file"`
	Destination DestinationConfig `yaml:"destination"`
}

const maximumSecretBytes = 4096

// ErrTokenUnavailable classifies every token-file or token-shape failure as one
// safe startup diagnostic. Paths, token contents, recipient IDs and raw errors
// never leave this package.
var ErrTokenUnavailable = errors.New("agent token is unavailable")

func (config Config) Validate() error {
	if err := platformconfig.ValidateSlug("adapter_id", config.AdapterID); err != nil {
		return err
	}
	if err := platformconfig.ValidateNATSURL(config.NATSURL); err != nil {
		return err
	}
	if !whatsappadapter.ValidRecipientID(config.RecipientID) {
		return errors.New("recipient_id must be one complete opaque user:<id> creator ID")
	}
	if config.TokenFile != "" && strings.TrimSpace(config.TokenFile) == "" {
		return errors.New("token_file must not be blank")
	}
	if err := platformconfig.ValidateSlug("destination key", config.Destination.Key); err != nil {
		return err
	}
	name := strings.TrimSpace(config.Destination.Name)
	if !utf8.ValidString(name) || name == "" || utf8.RuneCountInString(name) > 200 {
		return errors.New("destination name must contain 1-200 characters after trimming")
	}
	return nil
}

func readToken(path string) (string, error) {
	// An explicit file selects file mode. Never fall back to an ambient token
	// when that file is missing or invalid.
	if path == "" {
		token := os.Getenv("WHATSAPP_AGENT_TOKEN")
		if !whatsappadapter.ValidToken(token) {
			return "", ErrTokenUnavailable
		}
		return token, nil
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", ErrTokenUnavailable
	}
	file, err := os.Open(path)
	if err != nil {
		return "", ErrTokenUnavailable
	}
	defer file.Close()
	info, err = file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return "", ErrTokenUnavailable
	}
	contents, err := io.ReadAll(io.LimitReader(file, maximumSecretBytes+1))
	if err != nil || len(contents) > maximumSecretBytes {
		return "", ErrTokenUnavailable
	}
	token := strings.TrimSpace(string(contents))
	if !whatsappadapter.ValidToken(token) {
		return "", ErrTokenUnavailable
	}
	return token, nil
}
