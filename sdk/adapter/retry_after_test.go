package adapter_test

import (
	"math"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/sdk/adapter"
)

func TestParseRetryAfter(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, time.December, 11, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name  string
		value string
		want  time.Duration
		ok    bool
	}{
		{"empty", "", 0, false},
		{"garbage", "soon", 0, false},
		{"negative", "-5", 0, false},
		{"zero", "0", 0, true},
		{"seconds", "120", 120 * time.Second, true},
		{"signed seconds", "+120", 120 * time.Second, true},
		{"saturates", "999999999999999", math.MaxInt64, true},
		{
			"largest duration",
			strconv.FormatInt(int64(math.MaxInt64/time.Second), 10),
			time.Duration((math.MaxInt64 / int64(time.Second)) * int64(time.Second)),
			true,
		},
		{
			"largest duration plus one",
			strconv.FormatInt(int64(math.MaxInt64/time.Second)+1, 10),
			math.MaxInt64,
			true,
		},
		{"overflows int64", "99999999999999999999", 0, false},
		{"date before now", now.Add(-time.Minute).Format(http.TimeFormat), 0, false},
		{"date at now", now.Format(http.TimeFormat), 0, true},
		{"date after now", now.Add(3 * time.Minute).Format(http.TimeFormat), 3 * time.Minute, true},
		{"far future date", "Fri, 31 Dec 9999 23:59:59 GMT", math.MaxInt64, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok := adapter.ParseRetryAfter(tc.value, now)
			if got != tc.want || ok != tc.ok {
				t.Fatalf("ParseRetryAfter(%q) = (%v, %t), want (%v, %t)", tc.value, got, ok, tc.want, tc.ok)
			}
		})
	}
}
