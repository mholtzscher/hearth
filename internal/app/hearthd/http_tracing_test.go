package hearthd //nolint:testpackage // Tests exercise package-private assembly and lifecycle behavior.

import "testing"

// This test protects HTTP span names: a request that matches no route is named
// by its method alone, so its path never becomes part of the span name.
func TestServerSpanNameUsesMethodWhenNoRouteMatched(t *testing.T) {
	t.Parallel()
	if got := serverSpanName("GET", ""); got != "GET" {
		t.Fatalf("unmatched span name = %q, want GET", got)
	}
	if got := serverSpanName(
		"POST",
		"/v1/entities/:entity_id/commands",
	); got != "POST /v1/entities/:entity_id/commands" {
		t.Fatalf("matched span name = %q", got)
	}
}
