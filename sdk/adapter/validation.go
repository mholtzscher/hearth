package adapter

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

const (
	maximumDisplayNameSize = 128

	notificationAccepted        = "accepted"
	notificationRejected        = "rejected"
	notificationUnknown         = "unknown"
	notificationDeadlineExpired = "deadline_expired"
	notificationInvalidResponse = "invalid_response"
	notificationOutcomeTimeout  = "outcome_timeout"
)

var (
	notificationKeyPattern    = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)
	notificationReasonPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
)

// ValidateSlug checks a configuration key against the Adapter SDK's slug rule.
// It is shared by Adapter configuration and test runtimes that must reject the
// same keys before connecting.
func ValidateSlug(field, value string) error {
	if !slugPattern.MatchString(value) {
		return fmt.Errorf("%s must match %s", field, slugPattern.String())
	}
	return nil
}

// ValidateName checks a display name against the Adapter SDK's 1-128 character
// rule.
func ValidateName(field, value string) error {
	if !validTextLength(value, maximumDisplayNameSize) {
		return fmt.Errorf("%s must contain 1-128 characters", field)
	}
	return nil
}

// ValidatePrefixedIdentity checks a canonical prefixed UUIDv7 identity such as
// "ndst_<uuid>". Core and the Adapter SDK mint the same identities.
func ValidatePrefixedIdentity(value, prefix string) error {
	if len(value) < len(prefix) || value[:len(prefix)] != prefix {
		return fmt.Errorf("invalid %s identity", prefix)
	}
	id, err := uuid.Parse(value[len(prefix):])
	if err != nil || id.Version() != 7 || id.Variant() != uuid.RFC4122 ||
		value != prefix+id.String() {
		return fmt.Errorf("invalid %s identity", prefix)
	}
	return nil
}

// ValidateNotificationKey checks a notification destination key using the
// shared notification descriptor rule.
func ValidateNotificationKey(key string) error {
	if !notificationKeyPattern.MatchString(key) {
		return fmt.Errorf("notification destination key must match %s", notificationKeyPattern.String())
	}
	return nil
}

// PrepareNotificationDestination validates and normalizes static notification
// destination metadata without a connected Adapter runtime. Core registration
// and scripted configuration share these bounds.
func PrepareNotificationDestination(key, name string) (string, error) {
	name, err := PrepareNotificationName(name)
	if err != nil || ValidateNotificationKey(key) != nil {
		return "", fmt.Errorf("invalid notification destination descriptor")
	}
	return name, nil
}

// PrepareNotificationName validates and trims a notification destination
// display name.
func PrepareNotificationName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if !utf8.ValidString(name) || !validTextLength(name, maximumNotificationNameSize) {
		return "", fmt.Errorf("invalid notification destination name")
	}
	return name, nil
}

// ValidateNotificationEvidence checks one terminal notification outcome. The
// outcome and reason-code vocabulary is the shared wire protocol; Core retains
// the evidence and validates it again at its persistence boundary.
func ValidateNotificationEvidence(outcome, reasonCode, receipt string) error {
	if outcome == notificationAccepted {
		if reasonCode != "" || !utf8.ValidString(receipt) || utf8.RuneCountInString(receipt) > 256 {
			return fmt.Errorf("invalid notification evidence")
		}
		return nil
	}
	if (outcome != notificationRejected && outcome != notificationNotSent && outcome != notificationUnknown) ||
		!notificationReasonPattern.MatchString(reasonCode) || receipt != "" {
		return fmt.Errorf("invalid notification evidence")
	}
	var allowed bool
	switch outcome {
	case notificationRejected:
		allowed = reasonCode == "destination_unknown" || reasonCode == "invalid_message" ||
			reasonCode == "provider_forbidden" ||
			reasonCode == "provider_rate_limited" ||
			reasonCode == "provider_rejected"
	case notificationNotSent:
		allowed = reasonCode == "destination_unavailable" || reasonCode == "adapter_busy" ||
			reasonCode == notificationDeadlineExpired
	case notificationUnknown:
		allowed = reasonCode == notificationOutcomeTimeout || reasonCode == notificationInvalidResponse ||
			reasonCode == "transport_error" ||
			reasonCode == "core_restarted" ||
			reasonCode == "provider_error"
	}
	if !allowed {
		return fmt.Errorf("invalid notification evidence")
	}
	return nil
}
