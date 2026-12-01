package accuweather

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/mholtzscher/hearth/contracts/functionschema"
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

// providerError exposes a safe reason code and tracks whether HTTP started so
// Functions can distinguish failed attempts from requests that never executed.
type providerError struct {
	reason  string
	started bool
}

func (e *providerError) Error() string { return e.reason }

type client struct {
	config         Config
	apiKey         string
	http           *http.Client
	now            func() time.Time
	mu             sync.Mutex
	throttledUntil time.Time
	locationKey    string
	forecastInput  *functionschema.Schema
	forecastOutput *functionschema.Schema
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
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	var err error
	c.forecastInput, c.forecastOutput, err = compileFunctionSchemas()
	if err != nil {
		return nil, err
	}
	return c, nil
}

// forecast requests up to days of allergy levels, starting today.
func (c *client) forecast(ctx context.Context, days int) (AllergyForecast, error) {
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
	result, err := decodeForecast(body, c.config.LocationName, received, days)
	if errors.Is(err, errNoAllergyData) {
		return AllergyForecast{}, &providerError{reason: reasonAllergyDataMissing, started: true}
	}
	if err != nil {
		return AllergyForecast{}, &providerError{reason: reasonInvalidResponse, started: true}
	}
	return result, nil
}

// location resolves the configured coordinates once. Concurrent first callers
// may each look it up; every lookup returns the same key.
func (c *client) location(ctx context.Context) (string, error) {
	c.mu.Lock()
	key := c.locationKey
	c.mu.Unlock()
	if key != "" {
		return key, nil
	}
	coordinates := strconv.FormatFloat(c.config.Latitude, 'f', -1, 64) + "," +
		strconv.FormatFloat(c.config.Longitude, 'f', -1, 64)
	body, _, err := c.request(ctx, "/locations/v1/cities/geoposition/search", url.Values{"q": {coordinates}})
	if err != nil {
		return "", err
	}
	key, err = decodeLocationKey(body)
	if err != nil {
		return "", &providerError{reason: reasonInvalidResponse, started: true}
	}
	c.mu.Lock()
	c.locationKey = key
	c.mu.Unlock()
	return key, nil
}

func (c *client) request(ctx context.Context, path string, query url.Values) ([]byte, time.Time, error) {
	if ctx.Err() != nil {
		return nil, time.Time{}, &providerError{reason: reasonCanceled}
	}
	c.mu.Lock()
	cooling := c.now().Before(c.throttledUntil)
	c.mu.Unlock()
	if cooling {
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
		return nil, time.Time{}, &providerError{reason: reasonProviderUnavailable, started: true}
	}
	defer resp.Body.Close()
	now := c.now().UTC()
	if resp.StatusCode == http.StatusTooManyRequests {
		c.cooldown(resp.Header, now)
		return nil, time.Time{}, &providerError{reason: reasonProviderThrottled, started: true}
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, time.Time{}, &providerError{reason: reasonAuthentication, started: true}
	}
	if resp.StatusCode != http.StatusOK {
		return nil, time.Time{}, &providerError{reason: reasonProviderUnavailable, started: true}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxProviderBody+1))
	if err != nil {
		return nil, time.Time{}, &providerError{reason: reasonProviderUnavailable, started: true}
	}
	if len(body) > maxProviderBody {
		return nil, time.Time{}, &providerError{reason: reasonInvalidResponse, started: true}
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
	c.mu.Lock()
	if until.After(c.throttledUntil) {
		c.throttledUntil = until
	}
	c.mu.Unlock()
}
