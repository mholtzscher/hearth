package automations //nolint:testpackage // Exercise the private local matcher and prepared traversal.

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestDateTimeMatchesLocalCalendar(t *testing.T) {
	t.Parallel()
	evening := DateTimeCondition{Time: &DateTimeRange{"15:00", "21:00"}}
	night := DateTimeCondition{Time: &DateTimeRange{"22:00", "06:00"}}
	season := DateTimeCondition{Annual: &DateTimeRange{"12-01", "01-06"}}
	leap := DateTimeCondition{Annual: &DateTimeRange{"02-29", "02-29"}}
	combined := DateTimeCondition{
		Time: night.Time, Annual: season.Annual, Date: &DateTimeRange{"2026-01-06", "2026-01-06"},
		Weekdays: []string{"mon", "tue"}, Months: []int{1, 2},
	}
	monday, february := combined, combined
	monday.Weekdays = []string{"mon"}
	february.Months = []int{2}
	for _, tc := range []struct {
		body DateTimeCondition
		when string
		want bool
	}{
		{evening, "2026-01-06 14:59:59", false},
		{evening, "2026-01-06 15:00:00", true},
		{evening, "2026-01-06 20:59:59", true},
		{evening, "2026-01-06 21:00:00", false},
		{night, "2026-01-06 00:00:00", true},
		{night, "2026-01-06 06:00:00", false},
		{season, "2025-11-30 18:00:00", false},
		{season, "2025-12-01 18:00:00", true},
		{season, "2026-01-06 18:00:00", true},
		{season, "2026-01-07 18:00:00", false},
		{leap, "2024-02-29 18:00:00", true},
		{leap, "2025-02-28 18:00:00", false},
		{leap, "2025-03-01 18:00:00", false},
		{combined, "2026-01-05 23:00:00", false},
		{combined, "2026-01-06 01:00:00", true},
		{monday, "2026-01-06 01:00:00", false},
		{february, "2026-01-06 01:00:00", false},
	} {
		local, err := time.Parse(time.DateTime, tc.when)
		if err != nil {
			t.Fatal(err)
		}
		if tc.body.matches(local) != tc.want {
			t.Errorf("%+v at %s: want %v", tc.body, tc.when, tc.want)
		}
	}
}

func TestDateTimeClockChanges(t *testing.T) {
	t.Parallel()
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	repeated := DateTimeCondition{Time: &DateTimeRange{"01:30", "01:31"}}
	skipped := DateTimeCondition{Time: &DateTimeRange{"02:00", "03:00"}}
	for _, hour := range []int{5, 6} {
		if !repeated.matches(time.Date(2026, 11, 1, hour, 30, 0, 0, time.UTC).In(zone)) {
			t.Errorf("missed repeated minute at %d:30 UTC", hour)
		}
	}
	change := time.Date(2026, 3, 8, 7, 0, 0, 0, time.UTC)
	if skipped.matches(change.Add(-time.Second).In(zone)) || skipped.matches(change.In(zone)) {
		t.Fatal("matched a skipped minute")
	}
}

func TestDateTimePreparationRejectsInvalidConstraints(t *testing.T) {
	t.Parallel()
	for _, body := range []DateTimeCondition{
		{},
		{Time: &DateTimeRange{"09:00", "09:00"}},
		{Time: &DateTimeRange{"9:00", "10:00"}},
		{Time: &DateTimeRange{"09:00", "12:60"}},
		{Time: &DateTimeRange{"00:00", "24:00"}},
		{Date: &DateTimeRange{"2026-01-02", "2026-01-01"}},
		{Date: &DateTimeRange{"2025-02-29", "2026-01-01"}},
		{Annual: &DateTimeRange{"02-29", "04-31"}},
		{Weekdays: []string{}}, {Weekdays: []string{"Mon"}}, {Weekdays: []string{"mon", "mon"}},
		{Months: []int{}}, {Months: []int{0}}, {Months: []int{13}}, {Months: []int{1, 1}},
	} {
		if _, err := NormalizeConditions(Condition{ID: "calendar", Body: body}); !errors.Is(err, ErrInvalidAutomation) {
			t.Errorf("%+v: expected invalid automation, got %v", body, err)
		}
	}
}

func dateTimeDefinition(fields string) json.RawMessage {
	return json.RawMessage(`{"name":"Calendar","enabled":true,"triggers":[],
		"conditions":{"id":"calendar","kind":"date_time",` + fields + `},
		"steps":[{"id":"wait","kind":"delay","duration_ms":1000}]}`)
}

func TestDateTimeDefinitionOwnsConstraints(t *testing.T) {
	t.Parallel()
	def, err := DecodeDefinitionWrite(dateTimeDefinition(`"time":{"start":"22:00","end":"06:00"},
		"date":{"start":"2024-02-29","end":"2024-02-29"},"annual":{"start":"02-29","end":"02-29"},
		"weekdays":["thu","mon"],"months":[2,1]`))
	if err != nil {
		t.Fatalf("decode: %+v", err)
	}
	want := DateTimeCondition{
		Time: &DateTimeRange{"22:00", "06:00"}, Date: &DateTimeRange{"2024-02-29", "2024-02-29"},
		Annual: &DateTimeRange{"02-29", "02-29"}, Weekdays: []string{"thu", "mon"}, Months: []int{2, 1},
	}
	owned, err := NormalizeConditions(*def.Conditions)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := EncodeDefinition(def)
	if err != nil {
		t.Fatal(err)
	}
	again, err := DecodeDefinition(raw)
	if err != nil {
		t.Fatal(err)
	}
	body := def.Conditions.Body.(DateTimeCondition)
	body.Time.Start, body.Date.Start, body.Annual.Start = "", "", ""
	body.Weekdays[0], body.Months[0] = "", 0
	for _, leaf := range []Condition{owned, *again.Conditions} {
		if leaf.Kind() != ConditionDateTime || leaf.ID != "calendar" || !reflect.DeepEqual(leaf.Body, want) {
			t.Errorf("unexpected calendar: %+v", leaf)
		}
		if ids, refErr := requiredPreparedConditionEntityIDs(leaf); refErr != nil || len(ids) != 0 {
			t.Errorf("prepared references = %v, %v", ids, refErr)
		}
	}
}

func TestDateTimeDefinitionRejectsInvalidFields(t *testing.T) {
	t.Parallel()
	for _, fields := range []string{
		`"time":null`, `"weekdays":null`, `"months":["1"]`, `"months":[1.5]`, `"months":[]`,
		`"time":{"start":"00:00"}`, `"time":{"start":"00:00","end":"12:00","zone":"UTC"}`,
		`"date":{"start":"2025-02-29","end":"2026-01-01"}`, `"time":{"start":1,"end":"01-01"}`,
		`"weekdays":["mon " ]`, `"timezone":"UTC"`,
	} {
		raw := dateTimeDefinition(`"annual":{"start":"01-01","end":"01-02"},` + fields)
		if _, err := DecodeDefinitionWrite(raw); !errors.Is(err, ErrInvalidAutomation) {
			t.Errorf("%s: got %v", fields, err)
		}
	}
}

func TestDateTimeDefinitionAcceptsExactMonthIntegers(t *testing.T) {
	t.Parallel()
	for _, fields := range []string{`"months":[1.0,12e0]`, `"months":[1e0,1.2e1]`} {
		def, err := DecodeDefinitionWrite(dateTimeDefinition(fields))
		if err != nil {
			t.Fatalf("%s: %v", fields, err)
		}
		if got := def.Conditions.Body.(DateTimeCondition).Months; !reflect.DeepEqual(got, []int{1, 12}) {
			t.Errorf("%s: got %v", fields, got)
		}
	}
}

func TestDateTimeDefinitionLocatesInvalidMonth(t *testing.T) {
	t.Parallel()
	for _, value := range []string{`"1"`, "1.5", "1.00000000000000000001", "0", "13e0", "18446744073709551617"} {
		_, err := DecodeDefinitionWrite(dateTimeDefinition(`"months":[2,` + value + `]`))
		problem, ok := errors.AsType[*DefinitionError](err)
		if !ok || len(problem.Issues) != 1 || problem.Issues[0].Path != "/conditions/months/1" {
			t.Errorf("%s: expected issue at second month, got %#v", value, problem)
		}
	}
}

func TestDateTimeDefinitionLocatesEqualMinutes(t *testing.T) {
	t.Parallel()
	raw := dateTimeDefinition(`"time":{"start":"15:00","end":"15:00"}`)
	_, err := DecodeDefinitionWrite(raw)
	problem, ok := errors.AsType[*DefinitionError](err)
	if !ok || len(problem.Issues) != 1 || problem.Issues[0].Path != "/conditions/time/end" {
		t.Fatalf("expected an issue at the end minute, got %+v", problem)
	}
}
