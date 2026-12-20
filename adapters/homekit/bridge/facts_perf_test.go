package homekit //nolint:testpackage // Exercises internal feed and binding publication.

import (
	"bytes"
	"context"
	"log/slog"
	"sync"
	"testing"
	"time"

	natsgo "github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	contractsv1 "github.com/mholtzscher/hearth/sdk/contracts/v1"
)

const factEntity = "ent_01900000-0000-7000-8000-000000000001"

func observationMessage() *stubFactMessage {
	headers := make(natsgo.Header)
	headers.Set(jetstream.MsgIDHeader, "fct_01900000-0000-7000-8000-000000000003")
	return &stubFactMessage{subject: "hearth.v1.core.fact.entity." + factEntity + ".observation.applied",
		headers: headers, data: []byte(`{
"id":"fct_01900000-0000-7000-8000-000000000003","schema":"urn:hearth:schema:observation-fact:v1",
"emitted_at":"2026-11-19T10:00:01Z","correlation_id":"cor_01900000-0000-7000-8000-000000000001",
"causation_id":"obs_01900000-0000-7000-8000-000000000003",
"data":{"observation_id":"obs_01900000-0000-7000-8000-000000000003",
"entity_id":"ent_01900000-0000-7000-8000-000000000001","disposition":"applied","value":true,
"adapter_received_at":"2026-11-19T10:00:00Z","observed_at":"2026-11-19T10:00:01Z"}}`)}
}

type unreadFact struct{ *stubFactMessage }

func (unreadFact) Headers() natsgo.Header { panic("unexpected tracing or decoding") }
func (unreadFact) Data() []byte           { panic("unexpected payload read") }

func TestFactFilterSkipsUnwatchedBeforeTracing(t *testing.T) {
	t.Parallel()
	feed := FactFeed{watchesEntity: func(string) bool { return false }}
	msg := unreadFact{observationMessage()}
	require.NoError(t, feed.apply(t.Context(), msg, nil))
	assert.True(t, msg.acked)
}

func TestFactFilterPreservesValidationAndDiscard(t *testing.T) {
	t.Parallel()
	validator, err := contractsv1.Compile()
	require.NoError(t, err)
	var logs bytes.Buffer
	feed := FactFeed{source: &FactSource{validator: validator, logger: slog.New(slog.NewTextHandler(&logs, nil))},
		watchesEntity: func(id string) bool { return id == factEntity }}
	var delivered []Fact
	deliver := func(_ context.Context, f Fact) error { delivered = append(delivered, f); return nil }
	msg := observationMessage()
	require.NoError(t, feed.apply(t.Context(), msg, deliver))
	assert.True(t, msg.acked)
	require.Len(t, delivered, 1)
	assert.Equal(t, factEntity, factEntityID(delivered[0]))
	invalid := observationMessage()
	invalid.data = bytes.ReplaceAll(invalid.data, []byte("adapter_received_at"), []byte("unexpected"))
	malformed := observationMessage()
	malformed.subject = "hearth.v1.core.fact.entity.bad.observation.applied"
	for _, bad := range []*stubFactMessage{invalid, malformed} {
		logs.Reset()
		require.NoError(t, feed.apply(t.Context(), bad, deliver))
		assert.True(t, bad.acked)
		assert.Contains(t, logs.String(), "invalid_fact")
		assert.Len(t, delivered, 1)
	}
}

func TestFactBindingsFanOutByEntity(t *testing.T) {
	t.Parallel()
	r := Runtime{inventory: Inventory{Entities: map[string]Entity{"power": {ID: "power"}}}}
	var updates, presses int
	item := &accessoryBuilder{
		bindings: []characteristicBinding{{entity: "power", update: func(Entity) { updates++ }}, {entity: "other"}},
		buttons:  []buttonBinding{{entity: "button", press: func(int) { presses++ }}, {entity: "other"}},
	}
	r.setAccessorsLocked([]*accessoryBuilder{item, item})
	assert.True(t, r.watchesEntity("power"))
	assert.True(t, r.watchesEntity("button"))
	assert.False(t, r.watchesEntity("absent"))
	now := time.Now()
	r.applyFact(ObservationFact{EntityID: "power", ObservationID: "obs_01900000-0000-7000-8000-000000000003",
		Value: []byte("true"), ObservedAt: now})
	r.applyFact(EntityEventFact{EntityID: "button", Name: "single", ReportedAt: now})
	assert.Equal(t, 2, updates)
	assert.Equal(t, 2, presses)
}

func TestFactFilterFailsOpenUntilReloadPublishes(t *testing.T) {
	t.Parallel()
	var r Runtime
	r.setAccessorsLocked([]*accessoryBuilder{{buttons: []buttonBinding{{entity: "old"}}}})
	assert.False(t, r.watchesEntity("new"))

	coordinator := reconciler{r: &r}
	coordinator.scheduleReload()
	defer coordinator.reloadTimer.Stop()
	assert.True(t, r.watchesEntity("new"))
	assert.True(t, r.watchesEntity("other"))

	r.setAccessorsLocked([]*accessoryBuilder{{buttons: []buttonBinding{{entity: "new"}}}})
	assert.True(t, r.watchesEntity("new"))
	assert.False(t, r.watchesEntity("old"))
	assert.False(t, r.watchesEntity("other"))
}

func TestFactFilterAcrossGenerations(t *testing.T) {
	t.Parallel()
	var r Runtime
	assert.True(t, r.watchesEntity("new"))
	var wg sync.WaitGroup
	wg.Go(func() {
		for range 1000 {
			assert.True(t, r.watchesEntity("new"))
		}
	})
	for range 100 {
		r.stopHAP()
		r.mu.Lock()
		r.setAccessorsLocked([]*accessoryBuilder{{buttons: []buttonBinding{{entity: "new"}}}})
		r.mu.Unlock()
	}
	wg.Wait()
	assert.False(t, r.watchesEntity("other"))
}

func BenchmarkFactApplyUnexposed(b *testing.B) { benchmarkFactApply(b, "other") }
func BenchmarkFactApplyExposed(b *testing.B)   { benchmarkFactApply(b, factEntity) }

func benchmarkFactApply(b *testing.B, watched string) {
	b.Helper()
	validator, err := contractsv1.Compile()
	require.NoError(b, err)
	var r Runtime
	r.setAccessorsLocked([]*accessoryBuilder{{bindings: []characteristicBinding{{entity: watched}}}})
	feed := FactFeed{source: &FactSource{validator: validator, logger: slog.New(slog.DiscardHandler)},
		watchesEntity: r.watchesEntity}
	msg := observationMessage()
	deliver := func(context.Context, Fact) error { return nil }
	b.ReportAllocs()
	for b.Loop() {
		if err = feed.apply(b.Context(), msg, deliver); err != nil {
			b.Fatal(err)
		}
	}
}
