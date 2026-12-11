package accuweather

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"go.opentelemetry.io/otel/attribute"

	"github.com/mholtzscher/hearth/sdk/adapter"
)

const (
	publishTimeout      = 30 * time.Second
	reasonPrefix        = "adapter.hearth-adapter-accuweather."
	pollTriggerInitial  = "initial"
	pollTriggerSchedule = "schedule"
	sdkFailureCode      = "sdk_failed"
)

// Session is the SDK capability consumed by the serial poll loop.
type Session interface {
	Register(context.Context, adapter.Registration) (adapter.Binding, error)
	SetHealth(context.Context, adapter.HealthReport) error
	ReportEntityAvailability(context.Context, []adapter.EntityAvailabilityReport) error
	PublishObservation(context.Context, adapter.Observation) (adapter.ObservationID, error)
}

// Adapter owns one configured allergy location. Run has one lifecycle owner.
type Adapter struct {
	session Session
	client  *client
	logger  *slog.Logger
	items   []item
}

func New(
	session Session,
	config Config,
	apiKey string,
	transport http.RoundTripper,
	logger *slog.Logger,
) (*Adapter, error) {
	if session == nil {
		return nil, errors.New("allergy Session is required")
	}
	provider, err := newClient(config, apiKey, transport)
	if err != nil {
		return nil, err
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Adapter{session: session, client: provider, items: items(),
		logger: logger.With(slog.String("component", "accuweather"))}, nil
}

// Run registers once, polls immediately, then polls again after each completed interval.
// No missed ticks or failed HTTP attempts are replayed.
func (a *Adapter) Run(ctx context.Context) error {
	ids, err := a.register(ctx)
	if err != nil {
		return err
	}
	trigger := pollTriggerInitial
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err = a.poll(ctx, ids, trigger); err != nil {
			if errors.Is(err, adapter.ErrClosed) || errors.Is(err, adapter.ErrRuntimeFenced) {
				return err
			}
			if ctx.Err() == nil {
				a.logger.WarnContext(ctx, "allergy evidence publication failed",
					slog.String("event", "accuweather.publication_failed"), slog.String("error_code", sdkFailureCode))
			}
		}
		trigger = pollTriggerSchedule
		timer := time.NewTimer(a.client.config.PollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

// poll traces one acquisition cycle around the Session work it performs.
func (a *Adapter) poll(ctx context.Context, ids map[string]string, trigger string) error {
	ctx, span := adapter.StartCycle(ctx, "adapter.poll", attribute.String("hearth.poll.trigger", trigger))
	published, failure, err := a.acquire(ctx, ids)
	span.SetAttributes(attribute.Int("hearth.poll.observations", published))
	// A throttle, a rejected credential, or a plan with no allergy data is an
	// expected provider response, not a fault the operator must act on.
	adapter.FinishCycle(ctx, span, failure,
		reasonProviderThrottled, reasonAuthentication, reasonAllergyDataMissing)
	return err
}

// acquire fetches one cycle of allergy evidence. It reports how many
// Observations it published and the fixed code for a failed cycle.
func (a *Adapter) acquire(ctx context.Context, ids map[string]string) (int, string, error) {
	forecast, requestErr := a.client.forecast(ctx)
	if ctx.Err() != nil {
		return 0, "", ctx.Err()
	}
	publication, cancel := context.WithTimeout(ctx, publishTimeout)
	defer cancel()
	if requestErr != nil {
		reason := reasonProviderUnavailable
		if failure, ok := errors.AsType[*providerError](requestErr); ok {
			reason = failure.reason
		}
		a.logger.WarnContext(ctx, "allergy acquisition failed", slog.String("event", "accuweather.request_failed"),
			slog.String("error_code", reason))
		return 0, reason, a.session.SetHealth(publication, adapter.HealthReport{Status: adapter.HealthUnhealthy,
			SourceObservedAt: a.client.now().UTC(), ReasonCode: reasonPrefix + reason})
	}
	received := forecast.RetrievedAt
	if err := a.session.SetHealth(
		publication,
		adapter.HealthReport{Status: adapter.HealthHealthy, SourceObservedAt: received},
	); err != nil {
		return 0, sdkFailureCode, err
	}
	availability, published, err := a.publishLevels(publication, ids, forecast.todayLevels(), received)
	if err != nil {
		return published, sdkFailureCode, err
	}
	outlook, err := a.publishOutlook(publication, ids, forecast, received)
	if err != nil {
		return published, sdkFailureCode, err
	}
	if err = a.session.ReportEntityAvailability(publication, append(availability, outlook)); err != nil {
		return published, sdkFailureCode, err
	}
	return published + 1, "", nil
}

// publishLevels publishes each present Entity value and reports every Entity's
// availability. A count is unavailable when its level is, or when the count alone
// is missing or invalid.
func (a *Adapter) publishLevels(
	ctx context.Context,
	ids map[string]string,
	levels map[string]Level,
	received time.Time,
) ([]adapter.EntityAvailabilityReport, int, error) {
	var availability []adapter.EntityAvailabilityReport
	published := 0
	for _, i := range a.items {
		observations := map[string]adapter.Observation{}
		if value, present := levels[i.field]; present {
			var err error
			if observations, err = i.observations(ids, value, received); err != nil {
				return nil, published, err
			}
		}
		for _, key := range i.entityKeys() {
			report := adapter.EntityAvailabilityReport{EntityID: ids[key], SourceObservedAt: received,
				Status: adapter.AvailabilityUnavailable, ReasonCode: reasonPrefix + reasonLevelUnavailable}
			if observation, present := observations[key]; present {
				if _, err := a.session.PublishObservation(ctx, observation); err != nil {
					return nil, published, err
				}
				published++
				report.Status, report.ReasonCode = adapter.AvailabilityAvailable, ""
			}
			availability = append(availability, report)
		}
	}
	return availability, published, nil
}
