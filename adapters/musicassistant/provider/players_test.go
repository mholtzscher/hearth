package musicassistant //nolint:testpackage // Tests the private poll failure classification.

import (
	"errors"
	"net/http"
	"testing"
)

// TestModeledProviderFailure protects the player-poll span classification: a 4xx
// provider response is a modeled rejection, while a timeout, a 5xx response,
// and a transport failure stay faults.
func TestModeledProviderFailure(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		err  error
		want bool
	}{
		{name: "bad request", err: statusError(http.StatusBadRequest), want: true},
		{name: "unauthorized", err: statusError(http.StatusUnauthorized), want: true},
		{name: "forbidden", err: statusError(http.StatusForbidden), want: true},
		{name: "throttled", err: statusError(http.StatusTooManyRequests), want: true},
		{name: "request timeout", err: statusError(http.StatusRequestTimeout), want: false},
		{name: "server error", err: statusError(http.StatusInternalServerError), want: false},
		{name: "transport failure", err: errors.New("synthetic transport failure"), want: false},
		{name: "no error", err: nil, want: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if got := modeledProviderFailure(test.err); got != test.want {
				t.Fatalf("modeledProviderFailure(%v) = %v, want %v", test.err, got, test.want)
			}
		})
	}
}
