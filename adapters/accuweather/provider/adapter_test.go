package accuweather //nolint:testpackage // Controls the poll clock and observes the SDK seam.

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/mholtzscher/hearth/sdk/adapter"
)

type recordingSession struct {
	mu           sync.Mutex
	registration adapter.Registration
	ids          map[string]string
	health       []adapter.HealthReport
	availability [][]adapter.EntityAvailabilityReport
	observations []adapter.Observation
}

func (s *recordingSession) snapshot() *recordingSession {
	s.mu.Lock()
	defer s.mu.Unlock()
	return &recordingSession{
		registration: s.registration,
		ids:          s.ids,
		health:       slices.Clone(s.health),
		availability: slices.Clone(s.availability),
		observations: slices.Clone(s.observations),
	}
}

func (s *recordingSession) Register(_ context.Context, r adapter.Registration) (adapter.Binding, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.registration = r
	s.ids = make(map[string]string)
	binding := adapter.Binding{BindingKey: r.BindingKey, DeviceID: "device"}
	for i, e := range r.Entities {
		id := fmt.Sprintf("ent_019a68f8-0000-7000-8000-%012d", i+1)
		s.ids[e.Key] = id
		binding.Entities = append(binding.Entities, adapter.EntityBinding{Key: e.Key, EntityID: id})
	}
	return binding, nil
}

func (s *recordingSession) SetHealth(_ context.Context, r adapter.HealthReport) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.health = append(s.health, r)
	return nil
}

func (s *recordingSession) ReportEntityAvailability(_ context.Context, r []adapter.EntityAvailabilityReport) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.availability = append(s.availability, r)
	return nil
}

func (s *recordingSession) PublishObservation(_ context.Context, o adapter.Observation) (adapter.ObservationID, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.observations = append(s.observations, o)
	return adapter.ObservationID(fmt.Sprintf("observation-%d", len(s.observations))), nil
}

// statesByKey decodes the observations of one poll by Entity key.
func (s *recordingSession) statesByKey(t *testing.T, observations []adapter.Observation) map[string]any {
	t.Helper()
	keys := make(map[string]string, len(s.ids))
	for key, id := range s.ids {
		keys[id] = key
	}
	states := make(map[string]any, len(observations))
	for _, o := range observations {
		var state any
		if err := json.Unmarshal(o.Value, &state); err != nil {
			t.Fatal(err)
		}
		states[keys[o.EntityID]] = state
	}
	return states
}

// scaleJSON is a category scale as the support codec encodes it.
func scaleJSON(words ...string) string {
	concerns := map[string]string{
		"Low": "normal", "Good": "normal", "Moderate": "elevated", "High": "elevated",
		"Unhealthy for sensitive groups": "elevated",
	}
	bands := make([]string, 0, len(words))
	for index, word := range words {
		concern, ok := concerns[word]
		if !ok {
			concern = "high"
		}
		bands = append(bands, fmt.Sprintf(`{"concern":%q,"from":%d,"words":%q}`, concern, index+1, word))
	}
	return `{"bands":[` + strings.Join(bands, ",") + `],"kind":"category"}`
}

func TestRegistrationDescribesLevelEntitiesWithTheirScales(t *testing.T) {
	t.Parallel()
	session := &recordingSession{}
	instance, err := New(session, testConfig(), "secret", &provider{}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = instance.register(t.Context()); err != nil {
		t.Fatal(err)
	}
	registration := session.snapshot().registration
	if registration.BindingKey != "location" || registration.Device.Name != "Home Allergy" ||
		registration.Device.Kind != "sensor" || len(registration.Entities) != 10 {
		t.Fatalf("registration = %+v", registration)
	}
	want := map[string]struct{ name, typ, support string }{
		"tree-pollen-level": {"Tree Pollen Level", "hearth.numericsensor/v1",
			`{"state":{"maximum":5,"minimum":1,"quantity_kind":"category_level","scale":` +
				scaleJSON("Low", "Moderate", "High", "Very high", "Extreme") + `,"unit":"1"},"operations":{}}`},
		"air-quality-level": {"Air Quality Level", "hearth.numericsensor/v1",
			`{"state":{"maximum":6,"minimum":1,"quantity_kind":"category_level","scale":` +
				scaleJSON(
					"Good",
					"Moderate",
					"Unhealthy for sensitive groups",
					"Unhealthy",
					"Very unhealthy",
					"Hazardous",
				) +
				`,"unit":"1"},"operations":{}}`},
		"mold-count": {
			"Mold Count",
			"hearth.numericsensor/v1",
			`{"state":{"maximum":1000000,"minimum":0,"quantity_kind":"allergen_concentration","unit":"/m³"},"operations":{}}`,
		},
	}
	for _, entity := range registration.Entities {
		expected, checked := want[entity.Key]
		if !checked {
			continue
		}
		if entity.Name != expected.name || entity.Type != expected.typ || string(entity.Support) != expected.support ||
			entity.ExternalID != "location/"+entity.Key {
			t.Errorf("%s = %s %s %s %s", entity.Key, entity.Name, entity.Type, entity.Support, entity.ExternalID)
		}
	}
}

func TestPollingPublishesTodaysLevelsAndRecovers(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		session := &recordingSession{}
		var failing atomic.Bool
		source := &provider{forecast: func() *http.Response {
			if failing.Load() {
				return response(http.StatusServiceUnavailable, "")
			}
			yesterday := allPollen()
			yesterday[4].CategoryValue, yesterday[4].Category = 1, "Low"
			// Today is the second day, so a stale first day must not become State.
			return response(http.StatusOK, forecastBody(t, time.Now().AddDate(0, 0, -1), yesterday, allPollen()))
		}}
		instance, err := New(session, testConfig(), "secret", source, slog.New(slog.DiscardHandler))
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 1)
		go func() { done <- instance.Run(ctx) }()
		synctest.Wait()
		recorded := session.snapshot()
		if len(recorded.health) != 1 || recorded.health[0].Status != adapter.HealthHealthy ||
			len(recorded.observations) != 10 || len(recorded.availability) != 1 {
			t.Fatalf("initial poll: health=%+v observations=%d", recorded.health, len(recorded.observations))
		}
		assertTodaysLevels(t, recorded)

		failing.Store(true)
		time.Sleep(time.Hour)
		synctest.Wait()
		recorded = session.snapshot()
		if len(recorded.health) != 2 || recorded.health[1].Status != adapter.HealthUnhealthy ||
			recorded.health[1].ReasonCode != reasonPrefix+reasonProviderUnavailable ||
			len(recorded.observations) != 10 || len(recorded.availability) != 1 {
			t.Fatalf("outage: health=%+v observations=%d", recorded.health, len(recorded.observations))
		}

		failing.Store(false)
		time.Sleep(time.Hour)
		synctest.Wait()
		recorded = session.snapshot()
		if len(recorded.health) != 3 || recorded.health[2].Status != adapter.HealthHealthy ||
			len(recorded.observations) != 20 || len(recorded.availability) != 2 || source.locations.Load() != 1 {
			t.Fatalf("recovery: health=%+v observations=%d locations=%d", recorded.health,
				len(recorded.observations), source.locations.Load())
		}
		cancel()
		synctest.Wait()
		if err = <-done; err != context.Canceled { //nolint:errorlint // Run returns the context error unchanged.
			t.Fatal(err)
		}
	})
}

func assertTodaysLevels(t *testing.T, recorded *recordingSession) {
	t.Helper()
	states := recorded.statesByKey(t, recorded.observations)
	for key, want := range map[string]any{
		"tree-pollen-level": 4.0, "mold-level": 2.0, "air-quality-level": 1.0,
		"tree-pollen-count": 120.0, "mold-count": 250.0,
	} {
		if states[key] != want {
			t.Errorf("%s = %v, want %v", key, states[key], want)
		}
	}
	for _, report := range recorded.availability[0] {
		if report.Status != adapter.AvailabilityAvailable {
			t.Errorf("availability = %+v", report)
		}
	}
	for _, o := range recorded.observations {
		if o.SourceUpdatedAt != nil ||
			o.AdapterReceivedAt != recorded.health[0].SourceObservedAt.Format(time.RFC3339Nano) {
			t.Fatalf("observation times = %+v", o)
		}
	}
}

// pollOnce registers and runs one poll against a forecast body.
func pollOnce(t *testing.T, body string) (*recordingSession, map[string]string) {
	t.Helper()
	session := &recordingSession{}
	source := &provider{forecast: func() *http.Response { return response(http.StatusOK, body) }}
	instance, err := New(session, testConfig(), "secret", source, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	ids, err := instance.register(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err = instance.poll(t.Context(), ids, pollTriggerSchedule); err != nil {
		t.Fatal(err)
	}
	return session.snapshot(), ids
}

func TestMissingLevelsAreUnavailableNotZero(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]func(*testing.T) string{
		"item missing today": func(t *testing.T) string {
			return forecastBody(t, time.Now(), slices.DeleteFunc(allPollen(), func(p pollenEntry) bool {
				return p.Name == "Mold"
			}))
		},
		"no day for today": func(t *testing.T) string {
			return forecastBody(t, time.Now().AddDate(0, 0, 1), allPollen())
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			recorded, ids := pollOnce(t, body(t))
			states := recorded.statesByKey(t, recorded.observations)
			if _, published := states["mold-level"]; published {
				t.Fatalf("published missing mold: %v", states)
			}
			mold := map[string]bool{ids["mold-level"]: true, ids["mold-count"]: true}
			for _, report := range recorded.availability[0] {
				if mold[report.EntityID] && (report.Status != adapter.AvailabilityUnavailable ||
					report.ReasonCode != reasonPrefix+reasonLevelUnavailable) {
					t.Fatalf("mold availability = %+v", report)
				}
			}
			if recorded.health[0].Status != adapter.HealthHealthy {
				t.Fatalf("health = %+v", recorded.health)
			}
		})
	}
}

func TestPlanWithoutAllergyDataIsUnhealthy(t *testing.T) {
	t.Parallel()
	recorded, _ := pollOnce(t, forecastBody(t, time.Now(), nil))
	if recorded.health[0].Status != adapter.HealthUnhealthy ||
		recorded.health[0].ReasonCode != reasonPrefix+reasonAllergyDataMissing || len(recorded.observations) != 0 {
		t.Fatalf("health = %+v observations = %d", recorded.health, len(recorded.observations))
	}
}

// TestPollTracesOneCycle protects the poll span boundary: the cycle records its
// trigger and published Observation count, and upstream work joins its trace.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestPollTracesOneCycle(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	// Restoring the original global delegate cannot detach a provider once
	// set, so install a no-op one.
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })

	pollOnce(t, forecastBody(t, time.Now(), allPollen()))
	var pollSpan sdktrace.ReadOnlySpan
	children := 0
	for _, span := range recorder.Ended() {
		if span.Name() == "adapter.poll" {
			pollSpan = span
		}
	}
	if pollSpan == nil {
		t.Fatal("missing poll span")
	}
	for _, span := range recorder.Ended() {
		if span.Parent().Equal(pollSpan.SpanContext()) {
			children++
		}
	}
	attrs := spanAttributes(pollSpan.Attributes())
	if children == 0 || attrs["hearth.poll.trigger"].AsString() != pollTriggerSchedule ||
		attrs["hearth.poll.observations"].AsInt64() != 10 || pollSpan.Status().Code != codes.Unset {
		t.Fatalf("children = %d, attributes = %v, status = %v", children, pollSpan.Attributes(), pollSpan.Status())
	}
}

func spanAttributes(entries []attribute.KeyValue) map[attribute.Key]attribute.Value {
	values := make(map[attribute.Key]attribute.Value, len(entries))
	for _, entry := range entries {
		values[entry.Key] = entry.Value
	}
	return values
}

// TestThrottledPollDoesNotFailSpan protects modeled provider failures: a
// throttled poll records error.type without an Error status, because a
// throttle is an expected provider response.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestThrottledPollDoesNotFailSpan(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	// Restoring the original global delegate cannot detach a provider once
	// set, so install a no-op one.
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })

	session := &recordingSession{}
	source := &provider{forecast: func() *http.Response {
		return response(http.StatusTooManyRequests, "")
	}}
	instance, err := New(session, testConfig(), "secret", source, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	ids, err := instance.register(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	_ = instance.poll(t.Context(), ids, pollTriggerSchedule)

	var pollSpan sdktrace.ReadOnlySpan
	for _, span := range recorder.Ended() {
		if span.Name() == "adapter.poll" {
			pollSpan = span
		}
	}
	if pollSpan == nil {
		t.Fatal("missing poll span")
	}
	attrs := spanAttributes(pollSpan.Attributes())
	if attrs["hearth.outcome"].AsString() != "failed" ||
		attrs["error.type"].AsString() != reasonProviderThrottled || pollSpan.Status().Code != codes.Unset {
		t.Fatalf("attributes = %v, status = %v", pollSpan.Attributes(), pollSpan.Status())
	}
}
