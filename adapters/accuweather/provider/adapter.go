package accuweather

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/mholtzscher/hearth/sdk/adapter"
)

const (
	publishTimeout = 30 * time.Second
	reasonPrefix   = "adapter.hearth-adapter-accuweather."
	sdkFailureCode = "sdk_failed"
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
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err = a.acquire(ctx, ids); err != nil {
			if errors.Is(err, adapter.ErrClosed) || errors.Is(err, adapter.ErrRuntimeFenced) {
				return err
			}
			if ctx.Err() == nil {
				a.logger.WarnContext(ctx, "allergy evidence publication failed",
					slog.String("event", "accuweather.publication_failed"), slog.String("error_code", sdkFailureCode))
			}
		}
		timer := time.NewTimer(a.client.config.PollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

// acquire fetches one cycle of allergy evidence.
func (a *Adapter) acquire(ctx context.Context, ids map[string]string) error {
	forecast, requestErr := a.client.forecast(ctx)
	if ctx.Err() != nil {
		return ctx.Err()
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
		return a.session.SetHealth(publication, adapter.HealthReport{Status: adapter.HealthUnhealthy,
			SourceObservedAt: a.client.now().UTC(), ReasonCode: reasonPrefix + reason})
	}
	received := forecast.RetrievedAt
	if err := a.session.SetHealth(
		publication,
		adapter.HealthReport{Status: adapter.HealthHealthy, SourceObservedAt: received},
	); err != nil {
		return err
	}
	availability, err := a.publishLevels(publication, ids, forecast.todayLevels(), received)
	if err != nil {
		return err
	}
	outlook, err := a.publishOutlook(publication, ids, forecast, received)
	if err != nil {
		return err
	}
	return a.session.ReportEntityAvailability(publication, append(availability, outlook))
}

// publishLevels publishes each present Entity value and reports every Entity's
// availability. A count is unavailable when its level is, or when the count alone
// is missing or invalid.
func (a *Adapter) publishLevels(
	ctx context.Context,
	ids map[string]string,
	levels map[string]Level,
	received time.Time,
) ([]adapter.EntityAvailabilityReport, error) {
	var availability []adapter.EntityAvailabilityReport
	for _, i := range a.items {
		observations := map[string]adapter.Observation{}
		if value, present := levels[i.field]; present {
			var err error
			if observations, err = i.observations(ids, value, received); err != nil {
				return nil, err
			}
		}
		for _, key := range i.entityKeys() {
			report := adapter.EntityAvailabilityReport{EntityID: ids[key], SourceObservedAt: received,
				Status: adapter.AvailabilityUnavailable, ReasonCode: reasonPrefix + reasonLevelUnavailable}
			if observation, present := observations[key]; present {
				if _, err := a.session.PublishObservation(ctx, observation); err != nil {
					return nil, err
				}
				report.Status, report.ReasonCode = adapter.AvailabilityAvailable, ""
			}
			availability = append(availability, report)
		}
	}
	return availability, nil
}
