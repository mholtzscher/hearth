package hearthd //nolint:testpackage // Tests exercise package-private assembly and lifecycle behavior.

import (
	"context"
	"testing"

	"github.com/nats-io/nats.go/jetstream"

	adaptersnats "github.com/mholtzscher/hearth/internal/modules/adapters/nats"
	platformnats "github.com/mholtzscher/hearth/internal/platform/nats"
)

// TestHealthProjectionReadinessClassifiesItsFaults protects the fixed reasons
// that hearth.core.ready reports for derived delivery. The integration test
// drives the live faults; these cases stop before any broker read.
func TestHealthProjectionReadinessClassifiesItsFaults(t *testing.T) {
	t.Parallel()
	uninitialized := &healthProjectionReadiness{}
	if got := readinessReason(uninitialized.Check(context.Background())); got != "health_dependencies_uninitialized" {
		t.Fatalf("uninitialized readiness reason = %q", got)
	}
	// A base failure keeps its own runtime code instead of becoming "unknown".
	withBaseFault := &healthProjectionReadiness{
		base:      readinessStub{err: readinessError{code: "sqlite_unavailable"}},
		jetstream: unstartedJetStream{},
		relay:     &adaptersnats.HealthRelay{},
		consumer:  &platformnats.Consumer{},
	}
	if got := readinessReason(withBaseFault.Check(context.Background())); got != "sqlite_unavailable" {
		t.Fatalf("base readiness reason = %q", got)
	}
}

// unstartedJetStream satisfies the dependency-presence check without a broker.
// A test that reaches a stream read must use the integration fixture instead.
type unstartedJetStream struct{ jetstream.JetStream }
