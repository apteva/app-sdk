package agentsystem

import (
	"strings"
	"testing"
	"time"
	_ "time/tzdata"
)

func TestScheduleNext(t *testing.T) {
	for _, c := range []struct {
		name      string
		s         Schedule
		now, want string
	}{
		{"later today", Schedule{Every: "day", At: "09:00"}, "2026-05-01T08:59:59Z", "2026-05-01T09:00:00Z"},
		{"exactly now is over", Schedule{Every: "day", At: "09:00"}, "2026-05-01T09:00:00Z", "2026-05-02T09:00:00Z"},
		{"local time in summer", Schedule{Every: "week", On: []string{"monday"}, At: "09:00", Timezone: "Europe/Paris"}, "2026-07-01T00:00:00Z", "2026-07-06T07:00:00Z"},
		{"local time in winter", Schedule{Every: "week", On: []string{"monday"}, At: "09:00", Timezone: "Europe/Paris"}, "2026-12-01T00:00:00Z", "2026-12-07T08:00:00Z"},
		{"across the clock change", Schedule{Every: "day", At: "09:00", Timezone: "Europe/Paris"}, "2026-03-28T08:00:00Z", "2026-03-29T07:00:00Z"},
		{"a repeated hour counts once", Schedule{Every: "day", At: "02:30", Timezone: "Europe/Paris"}, "2026-10-25T01:30:00Z", "2026-10-26T01:30:00Z"},
		{"local date differs", Schedule{Every: "day", At: "00:30", Timezone: "Asia/Tokyo"}, "2026-05-01T15:00:00Z", "2026-05-01T15:30:00Z"},
		{"several weekdays", Schedule{Every: "week", On: []string{"friday", "tuesday"}, At: "10:00"}, "2026-05-01T10:00:00Z", "2026-05-05T10:00:00Z"},
		{"last day of a short month", Schedule{Every: "month", Day: 31, At: "18:00"}, "2026-02-01T00:00:00Z", "2026-02-28T18:00:00Z"},
		{"next month", Schedule{Every: "month", Day: 1, At: "08:00"}, "2026-12-01T08:00:00Z", "2027-01-01T08:00:00Z"},
		{"hour", Schedule{Every: "hour", At: "00:15"}, "2026-05-01T09:15:00Z", "2026-05-01T10:15:00Z"},
		{"hour with a half hour zone", Schedule{Every: "hour", At: "00:00", Timezone: "Asia/Kolkata"}, "2026-05-01T09:10:05.5Z", "2026-05-01T09:30:00Z"},
	} {
		now, err := time.Parse(time.RFC3339Nano, c.now)
		if err != nil {
			t.Fatal(err)
		}
		if err := c.s.Validate(); err != nil {
			t.Error(c.name, err)
		}
		if got := c.s.Next(now).Format(time.RFC3339); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}

func TestScheduleTriggers(t *testing.T) {
	doc := strings.Replace(workTeam, "triggers:\n", `triggers:
  weekly: {agent: lead, title: Weekly report, message: Prepare the report., schedule: {every: week, on: [monday], at: "09:00", timezone: Europe/Paris}}
`, 1)
	s, err := Parse([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Triggers["weekly"].Schedule.String(); got != "every monday at 09:00 Europe/Paris" {
		t.Fatal(got)
	}
	for _, x := range [][2]string{
		{"every: week", "every: year"}, {"every: week, on: [monday]", "every: week"}, {"every: week", "every: day"}, {"[monday]", "[monday, monday]"}, {"[monday]", "[someday]"},
		{`"09:00"`, `"9:00"`}, {`"09:00"`, `"25:00"`}, {"Europe/Paris", "Mars/Base"}, {"Europe/Paris", "Local"}, {"every: week, on: [monday]", "every: month, day: 32"},
		{"message: Prepare the report., ", ""}, {"message: Prepare", "capability: crm, message: Prepare"}, {"message: Prepare", "events: [x], message: Prepare"},
		{"title: Weekly report, ", "title: Weekly report, conversation: customer, "},
	} {
		if changed := strings.Replace(doc, x[0], x[1], 1); changed == doc {
			t.Error("nothing replaced", x)
		} else if _, err := Parse([]byte(changed)); err == nil {
			t.Error("accepted", x)
		}
	}
	c := Scenario{Input: ScenarioInput{Kind: "schedule", Topic: "weekly", Agent: "lead"}, Script: []ScriptStep{{Agent: "lead", Action: "send", To: Owner, Message: "Ready"}},
		Expect: []Expectation{{ResponseReceived: &Pair{From: "lead", To: Scheduler}}, {MessageSent: &Pair{From: "lead", To: Owner}}}}
	if err := s.ValidateScenario(c); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*ScenarioInput){
		"agent":   func(in *ScenarioInput) { in.Agent = "desk" },
		"message": func(in *ScenarioInput) { in.Message = "Other text" },
		"event":   func(in *ScenarioInput) { in.Agent, in.Topic = "desk", "customer" },
	} {
		bad := c
		change(&bad.Input)
		if s.ValidateScenario(bad) == nil {
			t.Error("accepted", name)
		}
	}
	// A fixture can still name a schedule that belongs to an app.
	c.Input = ScenarioInput{Kind: "schedule", Topic: "app-job", Agent: "lead", Message: "Run"}
	if err := s.ValidateScenario(c); err != nil {
		t.Fatal(err)
	}
}

func TestOneTimeSchedule(t *testing.T) {
	s := Schedule{Once: "2027-01-03T15:00:00+01:00"}
	instant := time.Date(2027, 1, 3, 14, 0, 0, 0, time.UTC)
	if s.Validate() != nil || s.Next(instant.Add(-time.Second)) != instant || !s.Next(instant).IsZero() || !s.Next(instant.Add(time.Hour)).IsZero() {
		t.Fatal(s)
	}
	for _, bad := range []Schedule{{Once: "2027-01-03T15:00:00"}, {Once: s.Once, Every: "day"}, {Once: s.Once, Timezone: "UTC"}, {Once: "invalid"}, {Once: s.Once, On: []string{"monday"}}} {
		if bad.Validate() == nil || !bad.Next(time.Time{}).IsZero() {
			t.Fatal(bad)
		}
	}
	trigger := Trigger{Agent: "planner", Title: "Venue", Message: "Draft it.", Schedule: &s, Due: "2027-01-03T14:00:00Z"}
	if (System{}).validateTrigger(trigger) == nil {
		t.Fatal("deadline equal to start")
	}
	trigger.Due = "2027-01-03T14:01:00Z"
	if err := (System{}).validateTrigger(trigger); err != nil {
		t.Fatal(err)
	}
}
