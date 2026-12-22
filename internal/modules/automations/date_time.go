package automations

import (
	"fmt"
	"slices"
	"time"
)

// DateTimeRange holds canonical local minutes, dates, or annual month-days.
type DateTimeRange struct{ Start, End string }

// DateTimeCondition requires every supplied household constraint to match.
type DateTimeCondition struct {
	Time, Date, Annual *DateTimeRange
	Weekdays           []string
	Months             []int
}

const (
	minuteLayout   = "15:04"
	monthDayLayout = "01-02"
)

func dateTimeWeekdays() [7]string {
	return [7]string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}
}

func (c DateTimeCondition) clone() DateTimeCondition {
	c.Time = c.Time.clone()
	c.Date = c.Date.clone()
	c.Annual = c.Annual.clone()
	c.Weekdays = slices.Clone(c.Weekdays)
	c.Months = slices.Clone(c.Months)
	return c
}

func (r *DateTimeRange) clone() *DateTimeRange {
	if r == nil {
		return nil
	}
	return new(*r)
}

func (c DateTimeCondition) validate() error {
	if c.Time == nil && c.Date == nil && c.Annual == nil && c.Weekdays == nil && c.Months == nil {
		return invalid("date_time requires at least one constraint")
	}
	if err := c.Time.validateBounds("time", minuteLayout); err != nil {
		return err
	}
	if c.Time != nil && c.Time.Start == c.Time.End {
		return bindingAt(invalid("time bounds must differ"), "time/end")
	}
	if err := c.Date.validateBounds("date", time.DateOnly); err != nil {
		return err
	}
	if c.Date != nil && c.Date.Start > c.Date.End {
		return bindingAt(invalid("date end must not precede start"), "date/end")
	}
	// Parse defaults a missing year to year zero, a leap year.
	if err := c.Annual.validateBounds("annual", monthDayLayout); err != nil {
		return err
	}
	return c.validateSets()
}

func (c DateTimeCondition) validateSets() error {
	if c.Weekdays != nil && len(c.Weekdays) == 0 {
		return bindingAt(invalid("weekdays cannot be empty"), "weekdays")
	}
	days := dateTimeWeekdays()
	for i, day := range c.Weekdays {
		if !slices.Contains(days[:], day) || slices.Contains(c.Weekdays[:i], day) {
			return bindingAt(invalid("expected a unique lowercase weekday"), fmt.Sprintf("weekdays/%d", i))
		}
	}
	if c.Months != nil && len(c.Months) == 0 {
		return bindingAt(invalid("months cannot be empty"), "months")
	}
	for i, month := range c.Months {
		if month < 1 || month > 12 || slices.Contains(c.Months[:i], month) {
			return bindingAt(invalid("expected a unique month from 1 to 12"), fmt.Sprintf("months/%d", i))
		}
	}
	return nil
}

func (r *DateTimeRange) validateBounds(field, layout string) error {
	if r == nil {
		return nil
	}
	for i, bound := range []string{r.Start, r.End} {
		parsed, err := time.Parse(layout, bound)
		if err != nil || parsed.Format(layout) != bound || (layout == time.DateOnly && parsed.Year() == 0) {
			return bindingAt(invalid("invalid calendar or clock bound"), field+[]string{"/start", "/end"}[i])
		}
	}
	return nil
}

// matches compares fixed-width local readings directly, including on days
// when a clock change repeats or skips minutes.
func (c DateTimeCondition) matches(local time.Time) bool {
	if c.Time != nil {
		minute := local.Format(minuteLayout)
		if !c.Time.contains(minute) || minute == c.Time.End {
			return false
		}
	}
	if c.Date != nil && !c.Date.contains(local.Format(time.DateOnly)) {
		return false
	}
	if c.Annual != nil && !c.Annual.contains(local.Format(monthDayLayout)) {
		return false
	}
	return (c.Weekdays == nil || slices.Contains(c.Weekdays, dateTimeWeekdays()[local.Weekday()])) &&
		(c.Months == nil || slices.Contains(c.Months, int(local.Month())))
}

func (r *DateTimeRange) contains(value string) bool {
	if r.Start > r.End {
		return value >= r.Start || value <= r.End
	}
	return r.Start <= value && value <= r.End
}
