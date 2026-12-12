package adaptertest

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/mholtzscher/hearth/sdk/adapter"
)

// ResponseKind identifies the Responder method attempted by a handler.
type ResponseKind string

const (
	Accepted    ResponseKind = "Accept"
	Rejected    ResponseKind = "Reject"
	Unavailable ResponseKind = "RejectUnavailable"
)

type ResponseAttempt struct {
	Kind    ResponseKind
	Message string
}

// Responder records one Command's response attempts and linked Observations.
// Its zero value is ready for use. Only the first attempt succeeds.
type Responder struct {
	mu       sync.Mutex
	attempts []ResponseAttempt
	linked   []adapter.Observation
}

func (r *Responder) Accept() (adapter.CommandEvidence, error) {
	if err := r.respond(Accepted, ""); err != nil {
		return nil, err
	}
	return commandEvidence{r}, nil
}

func (r *Responder) Reject(message string) error {
	return r.respond(Rejected, message)
}

func (r *Responder) RejectUnavailable(message string) error {
	return r.respond(Unavailable, message)
}

func (r *Responder) respond(kind ResponseKind, message string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.attempts = append(r.attempts, ResponseAttempt{Kind: kind, Message: message})
	if len(r.attempts) > 1 {
		return adapter.ErrAlreadyResponded
	}
	return nil
}

// Attempts returns the first response followed by any refused attempts.
func (r *Responder) Attempts() []ResponseAttempt {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.attempts)
}

// RequireResponse checks for exactly one attempt of the expected kind and
// returns its message for provider-specific assertions.
func (r *Responder) RequireResponse(t *testing.T, want ResponseKind) string {
	t.Helper()
	attempts := r.Attempts()
	if len(attempts) != 1 || attempts[0].Kind != want {
		t.Fatalf("response attempts = %+v, want exactly one %s", attempts, want)
	}
	return attempts[0].Message
}

type commandEvidence struct {
	responder *Responder
}

func (e commandEvidence) PublishObservation(
	_ context.Context,
	observation adapter.Observation,
) (adapter.ObservationID, error) {
	r := e.responder
	r.mu.Lock()
	defer r.mu.Unlock()
	r.linked = append(r.linked, cloneObservation(observation))
	return adapter.ObservationID(fmt.Sprintf("obs-linked-%d", len(r.linked))), nil
}

// Observations returns a snapshot of evidence published through Accept.
func (r *Responder) Observations() []adapter.Observation {
	r.mu.Lock()
	defer r.mu.Unlock()
	linked := slices.Clone(r.linked)
	for i, observation := range linked {
		linked[i] = cloneObservation(observation)
	}
	return linked
}

func cloneObservation(observation adapter.Observation) adapter.Observation {
	observation.Value = slices.Clone(observation.Value)
	if observation.SourceUpdatedAt != nil {
		updated := *observation.SourceUpdatedAt
		observation.SourceUpdatedAt = &updated
	}
	return observation
}
