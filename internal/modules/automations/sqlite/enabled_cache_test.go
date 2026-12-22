package sqlite_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/automations/sqlite"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// cacheStore supplies definition rows and counts database calls. The
// integration suite separately checks SQLite persistence and receipt semantics.
type cacheStore struct {
	onList   func()
	onCreate func()

	rows           [][]driver.Value
	lists          atomic.Int64
	begins         atomic.Int64
	progressWrites atomic.Int64
	progressReads  atomic.Int64
}

func (s *cacheStore) Connect(context.Context) (driver.Conn, error) { return s, nil }
func (*cacheStore) Driver() driver.Driver                          { return nil }
func (*cacheStore) Close() error                                   { return nil }
func (*cacheStore) Commit() error                                  { return nil }
func (*cacheStore) Rollback() error                                { return nil }

func (*cacheStore) Prepare(string) (driver.Stmt, error) {
	return nil, driver.ErrSkip
}

func (s *cacheStore) Begin() (driver.Tx, error) {
	s.begins.Add(1)
	return s, nil
}

func (s *cacheStore) ExecContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Result, error) {
	if s.onCreate != nil && strings.Contains(query, "CreateAutomation") {
		s.onCreate()
	}
	if strings.Contains(query, "UpsertAutomationSequence") {
		s.progressWrites.Add(1)
	}
	return driver.RowsAffected(1), nil
}

func (s *cacheStore) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	switch {
	case strings.Contains(query, "ListEnabledAutomations"):
		s.lists.Add(1)
		rows := &cacheRows{values: s.rows}
		if s.onList != nil {
			s.onList()
		}
		return rows, nil
	case strings.Contains(query, "ListAutomationSequences"):
		s.progressReads.Add(1)
		return &cacheRows{}, nil
	case strings.Contains(query, "GetAutomation"):
		return &cacheRows{values: s.rows[:1]}, nil
	case strings.Contains(query, "GetObservationReceiveOrder"):
		return &cacheRows{values: [][]driver.Value{{int64(1)}}}, nil
	case strings.Contains(query, "CountFactReceipts"), strings.Contains(query, "CountRunningRuns"):
		return &cacheRows{values: [][]driver.Value{{int64(0)}}}, nil
	default:
		return nil, fmt.Errorf("unexpected cache query: %s", query)
	}
}

type cacheRows struct {
	values [][]driver.Value
}

func (r *cacheRows) Columns() []string {
	if len(r.values) == 0 {
		return make([]string, 5)
	}
	return make([]string, len(r.values[0]))
}

func (*cacheRows) Close() error { return nil }

func (r *cacheRows) Next(dest []driver.Value) error {
	if len(r.values) == 0 {
		return io.EOF
	}
	copy(dest, r.values[0])
	r.values = r.values[1:]
	return nil
}

func cacheEntity(i int) devices.EntityID {
	return devices.EntityID(fmt.Sprintf("ent_01980000-0000-7000-8000-%012d", i))
}

func cacheDefinition(i int) automations.Definition {
	return automations.Definition{
		Name: "Warm", Enabled: true,
		Triggers: []automations.Trigger{{ID: "warm", Body: automations.ObservationTrigger{
			EntityID: cacheEntity(i), Dispositions: []devices.ObservationDisposition{devices.DispositionApplied},
			Comparisons: []automations.ObservationComparison{{
				Operator: automations.ComparisonGreaterThan, Operand: json.RawMessage("20"),
			}},
		}}},
		Conditions: &automations.Condition{ID: "allowed", Body: automations.EntityStateCondition{
			EntityID: cacheEntity(100), Operator: automations.ComparisonEqual, Operand: json.RawMessage("true"),
		}},
		Variables: map[automations.VariableName]automations.ValueBinding{
			"ready": {Body: automations.ExpressionValue{Source: "2 > 1"}},
		},
		Steps: []automations.Step{{ID: "wait", Body: automations.DelayStep{DurationMS: 1000}}},
	}
}

func cacheRepository(t testing.TB, definitions ...automations.Definition) (*sqlite.AutomationRepository, *cacheStore) {
	t.Helper()
	store := &cacheStore{}
	const stamp = "2026-01-01T00:00:00.000000000Z"
	for i, definition := range definitions {
		_, raw, err := automations.NormalizeAndEncodeDefinition(definition)
		if err != nil {
			t.Fatal(err)
		}
		id := fmt.Sprintf("aut_01980000-0000-7000-8000-%012d", i)
		store.rows = append(store.rows, []driver.Value{id, int64(1), string(raw), stamp, stamp})
	}
	db := sql.OpenDB(store)
	t.Cleanup(func() { _ = db.Close() })
	return sqlite.NewAutomationRepository(db, automations.Dependencies{}, automations.DiscardRunCompleted), store
}

func cacheState() devices.EntityStateSnapshot {
	id := cacheEntity(100)
	return devices.EntityStateSnapshot{Entries: map[devices.EntityID]devices.EntityStateSnapshotEntry{
		id: {EntityID: id, Exists: true, State: &devices.State{
			EntityID: id, Value: devices.Value("true"), ObservedAt: cacheFact(1).EmittedAt,
			ObservationID: "obs_01980000-0000-7000-8000-000000000002",
		}},
	}}
}

func cacheFact(entity int) automations.ObservationFact {
	return automations.ObservationFact{
		FactID: "fct_01980000-0000-7000-8000-000000000001", ObservationID: "obs_01980000-0000-7000-8000-000000000001",
		EntityID: cacheEntity(entity), Disposition: devices.DispositionApplied, Value: devices.Value("25"),
		EmittedAt: time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC),
	}
}

func TestEnabledCacheEmptyList(t *testing.T) {
	t.Parallel()
	repo, store := cacheRepository(t)
	for range 2 {
		got, err := repo.ListEnabledAutomations(t.Context())
		if err != nil || got == nil || len(got) != 0 || store.lists.Load() != 1 {
			t.Fatalf("empty list = %#v, %v; reads = %d", got, err, store.lists.Load())
		}
	}
}

func TestEnabledCacheReloadsAfterEachDefinitionCommit(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	def := cacheDefinition(1)
	repo, store := cacheRepository(t, def)
	check := func(want int64) automations.Record {
		t.Helper()
		records, err := repo.ListEnabledAutomations(ctx)
		if err != nil || len(records) != 1 || records[0].ID == "" || store.lists.Load() != want {
			t.Fatalf("list = %v, %v; reads = %d, want %d", records, err, store.lists.Load(), want)
		}
		record := records[0]
		records[0] = automations.Record{}
		return record
	}
	check(1)
	record := check(1)
	if _, err := repo.CreateAutomation(ctx, def); err != nil {
		t.Fatal(err)
	}
	check(2)
	if _, err := repo.ReplaceAutomation(ctx, record.ID, 1, def); err != nil {
		t.Fatal(err)
	}
	check(3)
	if err := repo.DeleteAutomation(ctx, record.ID, 1); err != nil {
		t.Fatal(err)
	}
	check(4)
}

func TestEnabledCacheRoutesDeviceFacts(t *testing.T) {
	t.Parallel()
	def := cacheDefinition(1)
	stage := automations.SequenceStage{
		EntityID: cacheEntity(2), ForSeconds: 10,
		Comparisons: []automations.ObservationComparison{{
			Operator: automations.ComparisonEqual, Operand: json.RawMessage("25"),
		}},
	}
	def.Triggers = append(def.Triggers, automations.Trigger{ID: "also_warm", Body: def.Triggers[0].Body})
	sensor := cacheDefinition(2)
	sensor.Triggers = []automations.Trigger{{
		ID: "sensor", Body: automations.SequenceTrigger{Stages: []automations.SequenceStage{stage}},
	}}
	repo, store := cacheRepository(t, def, sensor)
	admit := func(entity int) automations.AdmissionResult {
		t.Helper()
		fact := cacheFact(entity)
		at := fact.EmittedAt
		result, err := repo.AdmitDeviceFact(t.Context(), fact, cacheState(), at, at.Add(-time.Hour), time.UTC)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	if got := admit(3); got.Outcome.MatchedAutomations != 0 || store.begins.Load() != 0 {
		t.Fatal("unrelated entity entered admission")
	}
	if got := admit(1); len(got.StartedRuns) != 1 || len(got.StartedRuns[0].MatchedTriggerIDs) != 2 {
		t.Fatalf("expected one run for both triggers: %+v", got)
	}
	if store.progressReads.Load() != 0 {
		t.Fatal("ordinary Fact admission read sequence progress")
	}
	if got := admit(2); len(got.StartedRuns) != 0 || store.progressWrites.Load() != 1 || store.lists.Load() != 1 {
		t.Fatalf(
			"sequence admission = %+v, progress writes = %d, reads = %d",
			got,
			store.progressWrites.Load(),
			store.lists.Load(),
		)
	}
}

func TestEnabledCacheRoutesEntityEventsInOrder(t *testing.T) {
	t.Parallel()
	def := cacheDefinition(1)
	def.Triggers = []automations.Trigger{{ID: "press", Body: automations.EntityEventTrigger{
		EntityID: cacheEntity(1), EventName: "pressed",
	}}}
	repo, _ := cacheRepository(t, def, def)
	at := cacheFact(1).EmittedAt
	fact := automations.EntityEventFact{
		FactID: cacheFact(1).FactID, EventID: "evt_01980000-0000-7000-8000-000000000001",
		EntityID: cacheEntity(1), Name: "pressed", EmittedAt: at,
	}
	got, err := repo.AdmitDeviceFact(t.Context(), fact, cacheState(), at, at, time.UTC)
	runs := got.StartedRuns
	if err != nil || len(runs) != 2 || runs[0].AutomationID >= runs[1].AutomationID {
		t.Fatalf("event runs = %v, %v", runs, err)
	}
}

func TestEnabledCacheRejectsColdSnapshotAcrossCommit(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	def := cacheDefinition(1)
	repo, store := cacheRepository(t, def)
	created := store.rows
	store.rows = nil
	store.onCreate = func() { store.rows = created }

	captured := make(chan struct{})
	release := make(chan struct{})
	store.onList = sync.OnceFunc(func() {
		close(captured)
		<-release
	})
	done := make(chan error, 1)
	go func() {
		_, err := repo.ListEnabledAutomations(ctx)
		done <- err
	}()
	select {
	case <-captured:
	case err := <-done:
		t.Fatalf("cold read returned before capturing rows: %v", err)
	}
	_, createErr := repo.CreateAutomation(ctx, def)
	close(release)
	if err := <-done; err != nil || createErr != nil {
		t.Fatalf("cold read: %v, create: %v", err, createErr)
	}

	got, err := repo.ListEnabledAutomations(ctx)
	if err != nil || len(got) != 1 || got[0].Definition.Name != def.Name {
		t.Fatalf("list after create = %v, %v; want %q", got, err, def.Name)
	}
}

func TestEnabledCacheConcurrentReadsAndInvalidation(t *testing.T) {
	t.Parallel()
	def := cacheDefinition(1)
	repo, _ := cacheRepository(t, def)
	var group sync.WaitGroup
	for range 4 {
		group.Go(func() {
			for range 10 {
				records, err := repo.ListEnabledAutomations(t.Context())
				if err != nil || len(records) != 1 || records[0].ID == "" {
					t.Errorf("concurrent list = %v, %v", records, err)
					return
				}
				records[0] = automations.Record{}
			}
		})
	}
	for range 10 {
		if _, err := repo.CreateAutomation(t.Context(), def); err != nil {
			t.Error(err)
		}
	}
	group.Wait()
}

func BenchmarkAdmitDeviceFactUnmatched(b *testing.B) { benchmarkCachedAdmission(b, 26, 0) }
func BenchmarkAdmitDeviceFactMatched(b *testing.B)   { benchmarkCachedAdmission(b, 1, 1) }

// Measure warm repository work with a driver double that accepts every write
// and reports no prior receipt or busy Run for each independent admission.
func benchmarkCachedAdmission(b *testing.B, entity, runs int) {
	definitions := make([]automations.Definition, 25)
	for i := range definitions {
		definitions[i] = cacheDefinition(i + 1)
	}
	repo, _ := cacheRepository(b, definitions...)
	ctx := b.Context()
	if _, err := repo.ListEnabledAutomations(ctx); err != nil {
		b.Fatal(err)
	}
	fact := cacheFact(entity)
	at := fact.EmittedAt
	snapshot := cacheState()
	b.ReportAllocs()
	for b.Loop() {
		got, err := repo.AdmitDeviceFact(ctx, fact, snapshot, at, at, time.UTC)
		if err != nil || len(got.StartedRuns) != runs {
			b.Fatalf("runs = %d, error = %v", len(got.StartedRuns), err)
		}
	}
}

func TestEnabledCacheReadsProgressOncePerRecord(t *testing.T) {
	t.Parallel()
	def := cacheDefinition(1)
	def.Triggers = nil
	stage := automations.SequenceStage{
		EntityID: cacheEntity(2), ForSeconds: 10,
		Comparisons: []automations.ObservationComparison{{
			Operator: automations.ComparisonEqual, Operand: json.RawMessage("25"),
		}},
	}
	for i := range 32 {
		def.Triggers = append(def.Triggers, automations.Trigger{
			ID:   automations.TriggerID(fmt.Sprintf("seq_%d", i)),
			Body: automations.SequenceTrigger{Stages: []automations.SequenceStage{stage, stage}},
		})
	}
	repo, store := cacheRepository(t, def)
	fact := cacheFact(2)
	ctx := t.Context()
	startup := fact.EmittedAt.Add(-time.Hour)
	if _, err := repo.AdmitDeviceFact(ctx, fact, cacheState(), fact.EmittedAt, startup, time.UTC); err != nil {
		t.Fatal(err)
	}
	if got := store.progressReads.Load(); got != 1 {
		t.Fatalf("progress reads for one routed Fact = %d, want 1", got)
	}
	records, err := repo.ListEnabledAutomations(ctx)
	if err != nil || len(records) != 1 || len(records[0].SequenceStatuses) != 0 {
		t.Fatalf("enabled cache: %d records, %v", len(records), err)
	}
	detail, err := repo.GetAutomation(ctx, records[0].ID)
	if err != nil || len(detail.SequenceStatuses) != 32 || store.progressReads.Load() != 2 {
		t.Fatalf("detail: %d statuses, %d total reads, %v",
			len(detail.SequenceStatuses), store.progressReads.Load(), err)
	}
}
