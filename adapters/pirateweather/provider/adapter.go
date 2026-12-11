package pirateweather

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
	reasonPrefix        = "adapter.hearth-adapter-pirateweather."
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

// Adapter owns one configured weather location. Run has one lifecycle owner;
// Functions may execute concurrently and share only the provider throttle.
type Adapter struct {
	session      Session
	client       *client
	logger       *slog.Logger
	measurements []measurement
}

func New(
	session Session,
	config Config,
	apiKey string,
	transport http.RoundTripper,
	logger *slog.Logger,
) (*Adapter, error) {
	if session == nil {
		return nil, errors.New("weather Session is required")
	}
	provider, err := newClient(config, apiKey, transport)
	if err != nil {
		return nil, err
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Adapter{session: session, client: provider, measurements: measurements(),
		logger: logger.With(slog.String("component", "pirateweather"))}, nil
}

func (a *Adapter) Functions() []adapter.Function { return a.client.functions() }

// Run registers once, then acquires new conditions after each completed interval.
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
				a.logger.WarnContext(ctx, "weather evidence publication failed",
					slog.String("event", "pirateweather.publication_failed"), slog.String("error_code", sdkFailureCode))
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
	// A throttle or a rejected credential is an expected provider response, not
	// a fault the operator must act on.
	adapter.FinishCycle(ctx, span, failure, reasonProviderThrottled, reasonProviderAuthentication)
	return err
}

// acquire fetches one cycle of weather evidence. It reports how many
// Observations it published and the fixed code for a failed cycle.
func (a *Adapter) acquire(ctx context.Context, ids map[string]string) (int, string, error) {
	poll, requestErr := a.client.poll(ctx)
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
		a.logger.WarnContext(ctx, "weather acquisition failed", slog.String("event", "pirateweather.request_failed"),
			slog.String("error_code", reason))
		return 0, reason, a.session.SetHealth(publication, adapter.HealthReport{Status: adapter.HealthUnhealthy,
			SourceObservedAt: a.client.now().UTC(), ReasonCode: reasonPrefix + reason})
	}
	report := poll.Current
	if err := a.session.SetHealth(
		publication,
		adapter.HealthReport{Status: adapter.HealthHealthy, SourceObservedAt: report.ReceivedAt},
	); err != nil {
		return 0, sdkFailureCode, err
	}
	published := 0
	availability := make([]adapter.EntityAvailabilityReport, 0, len(a.measurements))
	for _, m := range a.measurements {
		entry := adapter.EntityAvailabilityReport{EntityID: ids[m.key], SourceObservedAt: report.ReceivedAt,
			Status: adapter.AvailabilityUnavailable, ReasonCode: reasonPrefix + "measurement_unavailable"}
		if value, present := report.Values[m.key]; present {
			observation, err := m.observation(entry.EntityID, value, report)
			if err != nil {
				return published, sdkFailureCode, err
			}
			if _, err = a.session.PublishObservation(publication, observation); err != nil {
				return published, sdkFailureCode, err
			}
			published++
			entry.Status, entry.ReasonCode = adapter.AvailabilityAvailable, ""
		}
		availability = append(availability, entry)
	}
	forecastAvailability, forecasts, err := a.publishForecasts(publication, ids, poll)
	if err != nil {
		return published, sdkFailureCode, err
	}
	published += forecasts
	availability = append(availability, forecastAvailability...)
	if err = a.session.ReportEntityAvailability(publication, availability); err != nil {
		return published, sdkFailureCode, err
	}
	return published, "", nil
}

func (a *Adapter) publishForecasts(
	ctx context.Context,
	ids map[string]string,
	poll pollResult,
) ([]adapter.EntityAvailabilityReport, int, error) {
	var availability []adapter.EntityAvailabilityReport
	published := 0
	for _, forecast := range []struct {
		key         string
		present     bool
		observation func(string) (adapter.Observation, error)
	}{
		{hourlyForecastKey, poll.Hourly != nil, func(id string) (adapter.Observation, error) {
			return hourlyObservation(id, *poll.Hourly)
		}},
		{dailyForecastKey, poll.Daily != nil, func(id string) (adapter.Observation, error) {
			return dailyObservation(id, *poll.Daily)
		}},
	} {
		entry := adapter.EntityAvailabilityReport{
			EntityID:         ids[forecast.key],
			SourceObservedAt: poll.Current.ReceivedAt,
			Status:           adapter.AvailabilityUnavailable,
			ReasonCode:       reasonPrefix + "forecast_unavailable",
		}
		if forecast.present {
			observation, err := forecast.observation(entry.EntityID)
			if err != nil {
				return nil, published, err
			}
			if _, err = a.session.PublishObservation(ctx, observation); err != nil {
				return nil, published, err
			}
			published++
			entry.Status, entry.ReasonCode = adapter.AvailabilityAvailable, ""
		}
		availability = append(availability, entry)
	}
	return availability, published, nil
}
