package accuweather

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mholtzscher/hearth/internal/process/telemetry"
)

const (
	providerBaseURL           = "https://dataservice.accuweather.com"
	requestTimeout            = 10 * time.Second
	maxProviderBody           = 1 << 20
	maxCooldown               = 31 * 24 * time.Hour
	maxForecastDays           = 5
	reasonInvalidResponse     = "invalid_response"
	reasonProviderUnavailable = "provider_unavailable"
	reasonProviderThrottled   = "provider_throttled"
	reasonAllergyDataMissing  = "allergy_data_missing"
	reasonCanceled            = "canceled"
	reasonAuthentication      = "provider_authentication"
	reasonLevelUnavailable    = "level_unavailable"
)

// providerError exposes a safe reason code, which poll publishes as the health reason.
type providerError struct {
	reason string
}

func (e *providerError) Error() string { return e.reason }

type client struct {
	config         Config
	apiKey         string
	http           *http.Client
	now            func() time.Time
	throttledUntil time.Time
	locationKey    string
}

func newClient(config Config, apiKey string, transport http.RoundTripper) (*client, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}
	if apiKey == "" || strings.TrimSpace(apiKey) != apiKey || strings.ContainsAny(apiKey, "\r\n") ||
		!utf8.ValidString(apiKey) {
		return nil, errors.New("invalid API key")
	}
	if transport == nil {
		transport = http.DefaultTransport
	}
	c := &client{config: config, apiKey: apiKey, now: time.Now, http: &http.Client{
		Transport:     telemetry.HTTPTransport(transport),
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	return c, nil
}

// forecast requests the five-day forecast and keeps its days from today.
func (c *client) forecast(ctx context.Context) (AllergyForecast, error) {
	key, err := c.location(ctx)
	if err != nil {
		return AllergyForecast{}, err
	}
	body, received, err := c.request(ctx, "/forecasts/v1/daily/5day/"+url.PathEscape(key),
		// Published category names depend on the language.
		url.Values{"details": {"true"}, "language": {"en-us"}})
	if err != nil {
		return AllergyForecast{}, err
	}
	result, err := decodeForecast(body, received, maxForecastDays)
	if errors.Is(err, errNoAllergyData) {
		return AllergyForecast{}, &providerError{reason: reasonAllergyDataMissing}
	}
	if err != nil {
		return AllergyForecast{}, &providerError{reason: reasonInvalidResponse}
	}
	return result, nil
}

// location resolves the configured coordinates once and caches the key.
func (c *client) location(ctx context.Context) (string, error) {
	if c.locationKey != "" {
		return c.locationKey, nil
	}
	coordinates := strconv.FormatFloat(c.config.Latitude, 'f', -1, 64) + "," +
		strconv.FormatFloat(c.config.Longitude, 'f', -1, 64)
	body, _, err := c.request(ctx, "/locations/v1/cities/geoposition/search", url.Values{"q": {coordinates}})
	if err != nil {
		return "", err
	}
	key, err := decodeLocationKey(body)
	if err != nil {
		return "", &providerError{reason: reasonInvalidResponse}
	}
	c.locationKey = key
	return key, nil
}

func (c *client) request(ctx context.Context, path string, query url.Values) ([]byte, time.Time, error) {
	if ctx.Err() != nil {
		return nil, time.Time{}, &providerError{reason: reasonCanceled}
	}
	if c.now().Before(c.throttledUntil) {
		return nil, time.Time{}, &providerError{reason: reasonProviderThrottled}
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, providerBaseURL+path+"?"+query.Encode(), nil)
	if err != nil {
		return nil, time.Time{}, &providerError{reason: reasonProviderUnavailable}
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, time.Time{}, &providerError{reason: reasonProviderUnavailable}
	}
	defer resp.Body.Close()
	now := c.now().UTC()
	if resp.StatusCode == http.StatusTooManyRequests {
		c.cooldown(resp.Header, now)
		return nil, time.Time{}, &providerError{reason: reasonProviderThrottled}
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, time.Time{}, &providerError{reason: reasonAuthentication}
	}
	if resp.StatusCode != http.StatusOK {
		return nil, time.Time{}, &providerError{reason: reasonProviderUnavailable}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxProviderBody+1))
	if err != nil {
		return nil, time.Time{}, &providerError{reason: reasonProviderUnavailable}
	}
	if len(body) > maxProviderBody {
		return nil, time.Time{}, &providerError{reason: reasonInvalidResponse}
	}
	return body, c.now().UTC(), nil
}

// cooldown honors Retry-After, else waits one poll interval.
func (c *client) cooldown(headers http.Header, now time.Time) {
	until := now.Add(c.config.PollInterval)
	if value := headers.Get("Retry-After"); value != "" {
		if seconds, err := strconv.ParseInt(value, 10, 64); err == nil && seconds >= 0 &&
			seconds <= int64(maxCooldown/time.Second) {
			until = now.Add(time.Duration(seconds) * time.Second)
		} else if parsed, parseErr := http.ParseTime(value); parseErr == nil && !parsed.Before(now) &&
			parsed.Sub(now) <= maxCooldown {
			until = parsed
		}
	}
	if until.After(c.throttledUntil) {
		c.throttledUntil = until
	}
}
