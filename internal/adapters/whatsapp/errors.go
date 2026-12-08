package whatsapp

import (
	"encoding/json"
	"net/http"

	"github.com/mholtzscher/hearth/sdk/adapter"
)

const (
	providerCodeAuth             = 190
	providerCodeTokenOrLength    = 100
	providerCodeInvalidParameter = 131009
	providerCodeNotAccepted      = 131016
)

type providerErrorEnvelope struct {
	Error providerError `json:"error"`
}

type providerError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// statusOutcome classifies only documented statuses, numeric codes and the
// documented field-name message. Provider text is never returned or logged.
// Callers pass only a complete, bounded body; an untrusted body is nil.
func statusOutcome(status int, body []byte) adapter.NotificationOutcome {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return outcome("rejected", "provider_forbidden")
	case http.StatusBadRequest:
		provider := parseProviderError(body)
		switch provider.Code {
		case providerCodeAuth:
			return outcome("rejected", "provider_forbidden")
		case providerCodeTokenOrLength:
			if provider.Message == "text.body" {
				return outcome("rejected", "invalid_message")
			}
			return outcome("rejected", "provider_forbidden")
		case providerCodeInvalidParameter:
			return outcome("rejected", "invalid_message")
		default:
			return outcome("rejected", "provider_rejected")
		}
	case http.StatusTooManyRequests:
		return outcome("rejected", "provider_rate_limited")
	case http.StatusServiceUnavailable:
		if parseProviderError(body).Code == providerCodeNotAccepted {
			return outcome("rejected", "provider_rejected")
		}
		return outcome("unknown", "provider_error")
	default:
		if status >= 400 && status < 500 {
			return outcome("rejected", "provider_rejected")
		}
		return outcome("unknown", "provider_error")
	}
}

func parseProviderError(body []byte) providerError {
	var envelope providerErrorEnvelope
	if json.Unmarshal(body, &envelope) != nil {
		return providerError{}
	}
	return envelope.Error
}
