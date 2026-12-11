package accuweather //nolint:testpackage // Exercises the private provider boundary and transport seam.

import (
	"errors"
	"math"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestConfigValidation(t *testing.T) {
	t.Parallel()
	c := testConfig()
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*Config){
		func(c *Config) { c.Latitude = math.NaN() }, func(c *Config) { c.Longitude = 181 },
		func(c *Config) { c.LocationName = " name " }, func(c *Config) { c.LocationName = "" },
		func(c *Config) { c.PollInterval = 14 * time.Minute }, func(c *Config) { c.PollInterval = 25 * time.Hour },
	} {
		bad := c
		change(&bad)
		if bad.Validate() == nil {
			t.Errorf("accepted invalid config: %+v", bad)
		}
	}
}

func TestRequestsResolveLocationOnceAndKeepKeyOutOfURLs(t *testing.T) {
	t.Parallel()
	var requests []*http.Request
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		requests = append(requests, r)
		if strings.HasPrefix(r.URL.Path, "/locations/") {
			return response(http.StatusOK, locationBody), nil
		}
		return response(http.StatusOK, forecastBody(t, time.Now(), allPollen())), nil
	})
	c := testClient(t, transport)
	for range 2 {
		if _, err := c.forecast(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if len(requests) != 3 {
		t.Fatalf("requests = %d, want one location lookup and two forecasts", len(requests))
	}
	location := requests[0].URL
	if location.Host != "dataservice.accuweather.com" || location.Path != "/locations/v1/cities/geoposition/search" ||
		location.Query().Get("q") != "45.42,-75.69" {
		t.Fatalf("location request = %s", location)
	}
	for _, forecast := range requests[1:] {
		if forecast.URL.Path != "/forecasts/v1/daily/5day/55487" || forecast.URL.Query().Get("details") != "true" {
			t.Fatalf("forecast request = %s", forecast.URL)
		}
	}
	for _, r := range requests {
		if r.Header.Get("Authorization") != "Bearer secret-test-key" || strings.Contains(r.URL.String(), "secret") {
			t.Fatalf("credential placement: %s %v", r.URL, r.Header)
		}
	}
}

func TestDecodeForecastLevels(t *testing.T) {
	t.Parallel()
	received := time.Date(2026, 5, 2, 3, 0, 0, 0, time.UTC) // 2026-05-01 22:00 at UTC-5.
	day := func(date, entries string) string {
		return `{"Date":"` + date + `T07:00:00-05:00","AirAndPollen":[` + entries + `]}`
	}
	tree := func(value string) string { return `{"Name":"Tree","Category":"High","CategoryValue":` + value + `}` }
	for name, test := range map[string]struct {
		body        string
		first       string
		startsToday bool
		levels      map[string]Level
		err         error
	}{
		"today uses the forecast's local date": {
			body:  `{"DailyForecasts":[` + day("2026-05-01", tree("4")) + `,` + day("2026-05-02", tree("2")) + `]}`,
			first: "2026-05-01", startsToday: true, levels: map[string]Level{"tree_pollen": {Level: 4, Category: "High"}},
		},
		"days before today are dropped": {
			body:  `{"DailyForecasts":[` + day("2026-04-30", tree("2")) + `,` + day("2026-05-01", tree("4")) + `]}`,
			first: "2026-05-01", startsToday: true, levels: map[string]Level{"tree_pollen": {Level: 4, Category: "High"}},
		},
		"only past days": {
			body: `{"DailyForecasts":[` + day("2026-04-30", tree("2")) + `]}`, err: errInvalidResponse,
		},
		"pollen counts are kept and invalid counts dropped": {
			body: `{"DailyForecasts":[` + day("2026-05-01", strings.Join([]string{
				`{"Name":"Tree","Value":120,"Category":"High","CategoryValue":4}`,
				`{"Name":"Grass","Value":-1,"Category":"Low","CategoryValue":1}`,
				`{"Name":"Mold","Value":2.5,"Category":"Low","CategoryValue":1}`,
				`{"Name":"AirQuality","Value":41,"Category":"Good","CategoryValue":1}`,
			}, ",")) + `]}`,
			first: "2026-05-01", startsToday: true, levels: map[string]Level{
				"tree_pollen":  {Level: 4, Category: "High", Count: new(120)},
				"grass_pollen": {Level: 1, Category: "Low"}, "mold": {Level: 1, Category: "Low"},
				"air_quality": {Level: 1, Category: "Good"},
			},
		},
		"air quality allows level six": {
			body: `{"DailyForecasts":[` + day("2026-05-01",
				`{"Name":"AirQuality","Category":"Hazardous","CategoryValue":6}`) + `]}`,
			first: "2026-05-01", startsToday: true, levels: map[string]Level{"air_quality": {Level: 6, Category: "Hazardous"}},
		},
		"pollen above five, fractions and missing categories are unavailable": {
			body: `{"DailyForecasts":[` + day("2026-05-01", strings.Join([]string{
				tree("6"), `{"Name":"Grass","Category":"Low","CategoryValue":1.5}`,
				`{"Name":"Mold","CategoryValue":2}`, `{"Name":"Ragweed","Category":"","CategoryValue":2}`,
				`{"Name":"AirQuality","Category":"Good","CategoryValue":1}`,
			}, ",")) + `]}`,
			first: "2026-05-01", startsToday: true, levels: map[string]Level{"air_quality": {Level: 1, Category: "Good"}},
		},
		"no day for today": {
			body:  `{"DailyForecasts":[` + day("2026-05-03", tree("4")) + `]}`,
			first: "2026-05-03", levels: map[string]Level{"tree_pollen": {Level: 4, Category: "High"}},
		},
		"no levels on any day": {
			body: `{"DailyForecasts":[` + day("2026-05-01", `{"Name":"UVIndex","Category":"Low","CategoryValue":1}`) + `]}`,
			err:  errNoAllergyData,
		},
		"dates must increase": {
			body: `{"DailyForecasts":[` + day("2026-05-02", tree("4")) + `,` + day("2026-05-01", tree("4")) + `]}`,
			err:  errInvalidResponse,
		},
		"dates must parse":     {body: `{"DailyForecasts":[{"Date":"tomorrow"}]}`, err: errInvalidResponse},
		"days are required":    {body: `{"DailyForecasts":[]}`, err: errInvalidResponse},
		"objects are required": {body: `[]`, err: errInvalidResponse},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			result, err := decodeForecast([]byte(test.body), received, maxForecastDays)
			if !errors.Is(err, test.err) {
				t.Fatalf("err = %v, want %v", err, test.err)
			}
			if err != nil {
				return
			}
			if result.Days[0].Date != test.first || result.startsToday != test.startsToday ||
				len(result.Days[0].Levels) != len(test.levels) {
				t.Fatalf("first=%s startsToday=%t levels=%+v", result.Days[0].Date, result.startsToday,
					result.Days[0].Levels)
			}
			for field, want := range test.levels {
				if got := result.Days[0].Levels[field]; got.Level != want.Level || got.Category != want.Category ||
					(got.Count == nil) != (want.Count == nil) || (got.Count != nil && *got.Count != *want.Count) {
					t.Errorf("%s = %+v, want %+v", field, result.Days[0].Levels[field], want)
				}
			}
		})
	}
}

func TestDecodeForecastTruncatesDaysFromToday(t *testing.T) {
	t.Parallel()
	now := time.Now()
	body := forecastBody(t, now.AddDate(0, 0, -1), nil, allPollen(), allPollen(), allPollen())
	result, err := decodeForecast([]byte(body), now, 2)
	if err != nil || len(result.Days) != 2 || !result.startsToday {
		t.Fatalf("days=%+v err=%v", result.Days, err)
	}
}

func TestProviderFailuresHaveSafeReasons(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		location, forecast *http.Response
		reason             string
	}{
		"rejected key":         {response(http.StatusUnauthorized, "secret"), nil, reasonAuthentication},
		"forbidden plan":       {nil, response(http.StatusForbidden, "secret"), reasonAuthentication},
		"server error":         {nil, response(http.StatusServiceUnavailable, ""), reasonProviderUnavailable},
		"invalid location key": {response(http.StatusOK, `{"Key":"../x"}`), nil, reasonInvalidResponse},
		"oversized body":       {nil, response(http.StatusOK, strings.Repeat(" ", maxProviderBody+1)), reasonInvalidResponse},
		"invalid forecast":     {nil, response(http.StatusOK, `{"DailyForecasts":{}}`), reasonInvalidResponse},
		"plan without details": {nil, response(http.StatusOK, forecastBody(t, time.Now(), nil)), reasonAllergyDataMissing},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := testClient(t, roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if strings.HasPrefix(r.URL.Path, "/locations/") {
					if test.location != nil {
						return test.location, nil
					}
					return response(http.StatusOK, locationBody), nil
				}
				return test.forecast, nil
			}))
			_, err := c.forecast(t.Context())
			failure, ok := errors.AsType[*providerError](err)
			if !ok || failure.reason != test.reason || strings.Contains(err.Error(), "secret") {
				t.Fatalf("err = %#v", err)
			}
		})
	}
}

func TestThrottlingSkipsRequestsUntilRetryAfter(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	c := testClient(t, roundTripFunc(func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		throttled := response(http.StatusTooManyRequests, "")
		throttled.Header.Set("Retry-After", "120")
		return throttled, nil
	}))
	now := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return now }
	_, err := c.forecast(t.Context())
	if failure, ok := errors.AsType[*providerError](err); !ok || failure.reason != reasonProviderThrottled {
		t.Fatalf("first err = %#v", err)
	}
	now = now.Add(119 * time.Second)
	_, err = c.forecast(t.Context())
	if failure, ok := errors.AsType[*providerError](err); !ok || failure.reason != reasonProviderThrottled ||
		calls.Load() != 1 {
		t.Fatalf("cooling err = %#v calls = %d", err, calls.Load())
	}
	now = now.Add(time.Second)
	_, _ = c.forecast(t.Context())
	if calls.Load() != 2 {
		t.Fatalf("calls after cooldown = %d", calls.Load())
	}
}

func TestThrottlingWithoutRetryAfterWaitsOneInterval(t *testing.T) {
	t.Parallel()
	c := testClient(t, roundTripFunc(func(*http.Request) (*http.Response, error) {
		return response(http.StatusTooManyRequests, ""), nil
	}))
	now := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return now }
	_, _ = c.forecast(t.Context())
	if !c.throttledUntil.Equal(now.Add(time.Hour)) {
		t.Fatalf("throttled until %s", c.throttledUntil)
	}
}

func TestCooldownPinsRetryAfterWait(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 12, 0, 0, 0, 0, time.UTC)
	const interval = 7 * time.Hour
	for name, test := range map[string]struct {
		retryAfter string
		want       time.Duration
	}{
		"empty":             {retryAfter: "", want: interval},
		"invalid":           {retryAfter: "soon", want: interval},
		"negative":          {retryAfter: "-5", want: interval},
		"zero":              {retryAfter: "0", want: 0},
		"two minutes":       {retryAfter: "120", want: 2 * time.Minute},
		"explicit sign":     {retryAfter: "+120", want: 2 * time.Minute},
		"one hour":          {retryAfter: "3600", want: time.Hour},
		"past one hour":     {retryAfter: "3601", want: 3601 * time.Second},
		"max cooldown":      {retryAfter: "2678400", want: maxCooldown},
		"over max cooldown": {retryAfter: "2678401", want: interval},
		"large int64":       {retryAfter: "999999999999999", want: interval},
		"int64 overflow":    {retryAfter: "99999999999999999999", want: interval},
		"date past": {
			retryAfter: now.Add(-time.Minute).Format(http.TimeFormat), want: interval,
		},
		"date now": {retryAfter: now.Format(http.TimeFormat), want: 0},
		"date ahead": {
			retryAfter: now.Add(3 * time.Minute).Format(http.TimeFormat), want: 3 * time.Minute,
		},
		"date two hours ahead": {
			retryAfter: now.Add(2 * time.Hour).Format(http.TimeFormat), want: 2 * time.Hour,
		},
		"date beyond max cooldown": {
			retryAfter: now.Add(32 * 24 * time.Hour).Format(http.TimeFormat), want: interval,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := testClient(t, nil)
			c.config.PollInterval = interval
			c.now = func() time.Time { return now }
			headers := make(http.Header)
			headers.Set("Retry-After", test.retryAfter)
			c.cooldown(headers, now)
			if got := c.throttledUntil.Sub(now); got != test.want {
				t.Fatalf("cooldown after %q = %s, want %s", test.retryAfter, got, test.want)
			}
		})
	}
}
