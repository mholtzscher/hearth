package adapter

import (
	"math"
	"net/http"
	"strconv"
	"time"
)

// ParseRetryAfter reads an HTTP Retry-After value as the wait from now.
// It accepts non-negative delta-seconds, using [strconv.ParseInt] syntax so a
// leading "+" is allowed, or an HTTP date at or after now. A zero wait, from
// "0" or a date equal to now, reports ok; callers decide whether zero means
// retry now. Delta-seconds that fit int64 but exceed [time.Duration]'s range,
// and far-future dates, saturate to [math.MaxInt64]; larger numbers and
// malformed, negative, or past values report false. It applies no ceiling;
// callers apply their own.
func ParseRetryAfter(value string, now time.Time) (time.Duration, bool) {
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil {
		if seconds < 0 {
			return 0, false
		}
		if seconds > int64(math.MaxInt64/time.Second) {
			return math.MaxInt64, true
		}
		return time.Duration(seconds) * time.Second, true
	}
	at, err := http.ParseTime(value)
	if err != nil || at.Before(now) {
		return 0, false
	}
	return at.Sub(now), true
}
