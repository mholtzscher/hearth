// Package whatsapp translates notification messages into single WhatsApp agent message sends.
package whatsapp

import (
	"crypto/tls"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/mholtzscher/hearth/internal/process/telemetry"
)

const (
	endpoint                 = "https://api.whatsapp.com/agent/v1/messages"
	maximumResponseBytes     = 64 * 1024
	maximumSecretBytes       = 4096
	maximumSendDuration      = 10 * time.Second
	maximumTitleCodePoints   = 256
	maximumTextCodePoints    = 2000
	maximumReceiptCodePoints = 256
	receiptPrefix            = "wamid."
	recipientPrefix          = "user:"
)

// Client owns one agent token, one creator recipient, and one local destination key.
type Client struct {
	token          string
	recipientID    string
	destinationKey string
	http           *http.Client
	inFlight       atomic.Bool
}

// New validates one outbound destination and constructs its provider transport.
// A nil transport selects HTTP/1-only HTTPS so a nonempty POST is not replayed.
func New(token, recipientID, destinationKey string, transport http.RoundTripper) (*Client, error) {
	if !ValidToken(token) {
		return nil, errors.New(
			"agent token must be nonempty text of at most 4096 bytes without whitespace or control characters",
		)
	}
	if !ValidRecipientID(recipientID) {
		return nil, errors.New("recipient_id must be one opaque user:<id> creator ID")
	}
	if destinationKey == "" {
		return nil, errors.New("destination key is required")
	}
	if transport == nil {
		configured, err := http1Transport()
		if err != nil {
			return nil, err
		}
		transport = configured
	}
	return &Client{
		token: token, recipientID: recipientID, destinationKey: destinationKey,
		http: &http.Client{Transport: telemetry.HTTPTransport(transport), Timeout: maximumSendDuration,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}, nil
}

// ValidToken reports whether value is one opaque agent token.
func ValidToken(token string) bool {
	if token == "" || len(token) > maximumSecretBytes || !utf8.ValidString(token) {
		return false
	}
	for _, value := range token {
		if unicode.IsSpace(value) || unicode.IsControl(value) {
			return false
		}
	}
	return true
}

// ValidRecipientID reports whether value is one complete opaque creator recipient.
// The provider ID is retained unchanged; phone numbers and agent IDs are not accepted.
func ValidRecipientID(value string) bool {
	if !utf8.ValidString(value) || !strings.HasPrefix(value, recipientPrefix) ||
		len(value) == len(recipientPrefix) {
		return false
	}
	for _, character := range value {
		if unicode.IsSpace(character) || unicode.IsControl(character) {
			return false
		}
	}
	return true
}

func http1Transport() (http.RoundTripper, error) {
	base, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return nil, errors.New("default HTTP transport is unavailable")
	}
	configured := base.Clone()
	// Go's HTTP/2 transport may retry POST after REFUSED_STREAM/GOAWAY,
	// including some pre-body failures without GetBody. Protocols alone can
	// leave a cloned transport with HTTP/2 ALPN and the registered h2 handler,
	// so clear both: NextProtos stops advertising h2, and TLSNextProto stops
	// the transport from installing HTTP/2 after the clone. HTTP/1 cannot
	// rewind this nonempty POST without GetBody.
	configured.Protocols = new(http.Protocols)
	configured.Protocols.SetHTTP1(true)
	if configured.TLSClientConfig == nil {
		configured.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	configured.TLSClientConfig.NextProtos = []string{"http/1.1"}
	configured.TLSNextProto = nil
	return configured, nil
}
