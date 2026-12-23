// Package binarykind owns the closed vocabulary of binary State meanings.
package binarykind

import (
	"encoding/json"
	"fmt"
	"strings"
)

const (
	Contact   = "contact"
	Vibration = "vibration"
)

// ValidateSupport checks a generated support reference. An absent kind leaves
// the boolean State unclassified.
func ValidateSupport(support any, kindPath string) error {
	raw, err := json.Marshal(support)
	if err != nil {
		return fmt.Errorf("encode support: %w", err)
	}
	var value any
	if decodeErr := json.Unmarshal(raw, &value); decodeErr != nil {
		return fmt.Errorf("decode support: %w", decodeErr)
	}
	for token := range strings.SplitSeq(strings.TrimPrefix(kindPath, "/"), "/") {
		container, ok := value.(map[string]any)
		if !ok {
			return fmt.Errorf("invalid support path %q", kindPath)
		}
		value, ok = container[token]
		if !ok {
			return nil
		}
	}
	kind, ok := value.(string)
	if !ok || (kind != Contact && kind != Vibration) {
		return fmt.Errorf("invalid binary kind at support path %q", kindPath)
	}
	return nil
}
