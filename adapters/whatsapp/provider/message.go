package whatsapp

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/mholtzscher/hearth/sdk/adapter"
)

// Send performs at most one POST. Transport errors never escape this credential boundary.
func (client *Client) Send(
	ctx context.Context,
	key string,
	message adapter.NotificationMessage,
) adapter.NotificationOutcome {
	if key != client.destinationKey {
		return outcome("rejected", "destination_unknown")
	}
	body, valid := renderMessage(message)
	if !valid {
		return outcome("rejected", "invalid_message")
	}
	if stopped, reason := submissionStopped(ctx); stopped {
		return outcome("not_sent", reason)
	}
	// One provider send is in flight per instance. Overlap is reported rather
	// than queued, since the provider's rolling limit is shared by the agent.
	if !client.inFlight.CompareAndSwap(false, true) {
		return outcome("not_sent", "adapter_busy")
	}
	defer client.inFlight.Store(false)
	payload, err := json.Marshal(messagePayload{
		MessagingProduct: "whatsapp",
		To:               client.recipientID,
		Type:             "text",
		Text:             messageText{Body: body},
	})
	if err != nil {
		return outcome("rejected", "invalid_message")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return outcome("rejected", "invalid_message")
	}
	// NewRequest recognizes bytes.Reader and installs GetBody. Remove rewind
	// capability so HTTP/1 cannot retry this nonempty POST on a reused connection.
	request.GetBody = nil
	request.Header.Set("Authorization", "Bearer "+client.token)
	request.Header.Set("Content-Type", "application/json")
	// Recheck after local preparation; no external call begins with known expiry.
	if stopped, reason := submissionStopped(ctx); stopped {
		return outcome("not_sent", reason)
	}
	response, err := client.http.Do(request)
	if err != nil {
		return outcome("unknown", "transport_error")
	}
	defer response.Body.Close()
	responseBody, readErr := io.ReadAll(io.LimitReader(response.Body, maximumResponseBytes+1))
	if len(responseBody) > maximumResponseBytes {
		if response.StatusCode == http.StatusOK {
			return outcome("unknown", "invalid_response")
		}
		return statusOutcome(response.StatusCode, nil)
	}
	if readErr != nil {
		if response.StatusCode == http.StatusOK {
			return outcome("unknown", "transport_error")
		}
		return statusOutcome(response.StatusCode, nil)
	}
	if response.StatusCode != http.StatusOK {
		return statusOutcome(response.StatusCode, responseBody)
	}
	return successOutcome(responseBody)
}

type messagePayload struct {
	MessagingProduct string      `json:"messaging_product"`
	To               string      `json:"to"`
	Type             string      `json:"type"`
	Text             messageText `json:"text"`
}

type messageText struct {
	Body string `json:"body"`
}

type messageResponse struct {
	Messages []messageReceipt `json:"messages"`
}

type messageReceipt struct {
	ID string `json:"id"`
}

// The shared title and text limits keep a rendered body at most 2258 code
// points (256 + 2 separator + 2000), below the provider's stated
// 4096-character maximum. The provider does not define how it counts characters,
// so this adapter enforces only the shared code-point contract.
func renderMessage(message adapter.NotificationMessage) (string, bool) {
	if !utf8.ValidString(message.Title) || !utf8.ValidString(message.Text) ||
		strings.TrimSpace(message.Text) == "" ||
		utf8.RuneCountInString(message.Title) > maximumTitleCodePoints ||
		utf8.RuneCountInString(message.Text) > maximumTextCodePoints {
		return "", false
	}
	body := message.Text
	if message.Title != "" {
		body = message.Title + "\n\n" + body
	}
	return body, true
}

func successOutcome(body []byte) adapter.NotificationOutcome {
	var response messageResponse
	if json.Unmarshal(body, &response) != nil || len(response.Messages) != 1 {
		return outcome("unknown", "invalid_response")
	}
	id := response.Messages[0].ID
	if !utf8.ValidString(id) || !strings.HasPrefix(id, receiptPrefix) || len(id) == len(receiptPrefix) ||
		utf8.RuneCountInString(id) > maximumReceiptCodePoints ||
		strings.ContainsFunc(strings.TrimPrefix(id, receiptPrefix), func(character rune) bool {
			return unicode.IsSpace(character) || unicode.IsControl(character)
		}) {
		return outcome("unknown", "invalid_response")
	}
	return adapter.NotificationOutcome{Outcome: "accepted", Receipt: id}
}

func submissionStopped(ctx context.Context) (bool, string) {
	if deadline, ok := ctx.Deadline(); ok && !time.Now().Before(deadline) {
		return true, "deadline_expired"
	}
	if ctx.Err() != nil {
		return true, "destination_unavailable"
	}
	return false, ""
}

func outcome(status, reason string) adapter.NotificationOutcome {
	return adapter.NotificationOutcome{Outcome: status, ReasonCode: reason}
}
