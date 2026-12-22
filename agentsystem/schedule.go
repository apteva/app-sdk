package agentsystem

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Scheduler is the sender of the message of a time trigger.
const Scheduler = "@schedule"

// Weekdays in the order that people list them.
var Weekdays = []string{"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"}

// Schedule is a repeating local time. It follows summer time: 09:00 stays 09:00.
type Schedule struct {
	Every string `json:"every" yaml:"every" enum:"hour,day,week,month"`
	// On lists the weekdays of a weekly schedule.
	On []string `json:"on,omitempty" yaml:"on,omitempty" enum:"monday,tuesday,wednesday,thursday,friday,saturday,sunday"`
	// Day is the day of a monthly schedule. A shorter month uses its last day.
	Day int `json:"day,omitempty" yaml:"day,omitempty"`
	// At is the local time as HH:MM. An hourly schedule uses only the minutes.
	At string `json:"at" yaml:"at"`
	// Timezone is an IANA name such as Europe/Paris. Empty means UTC.
	Timezone string `json:"timezone,omitempty" yaml:"timezone,omitempty"`
}

func (s Schedule) parts() (at time.Time, zone *time.Location, err error) {
	if at, err = time.Parse("15:04", s.At); err != nil || len(s.At) != 5 {
		return at, nil, errors.New("set at to a time such as 09:00")
	}
	if s.Timezone == "Local" {
		return at, nil, errors.New("use a time zone name such as Europe/Paris")
	}
	if zone, err = time.LoadLocation(s.Timezone); err != nil {
		return at, nil, fmt.Errorf("unknown time zone %q", s.Timezone)
	}
	return at, zone, nil
}

// Validate reports what is wrong in words for a person.
func (s Schedule) Validate() error {
	if _, _, err := s.parts(); err != nil {
		return err
	}
	if !slices.Contains([]string{"hour", "day", "week", "month"}, s.Every) {
		return errors.New("set every to hour, day, week or month")
	}
	if (s.Every == "week") != (len(s.On) > 0) {
		return errors.New("a weekly schedule, and only that, lists its weekdays in on")
	}
	for i, d := range s.On {
		if !slices.Contains(Weekdays, d) || slices.Contains(s.On[:i], d) {
			return fmt.Errorf("unknown or repeated weekday %q", d)
		}
	}
	if s.Every == "month" && (s.Day < 1 || s.Day > 31) || s.Every != "month" && s.Day != 0 {
		return errors.New("a monthly schedule, and only that, has a day from 1 to 31")
	}
	return nil
}

// Next is the first time after now, in UTC. An invalid schedule has none.
func (s Schedule) Next(now time.Time) time.Time {
	at, zone, err := s.parts()
	if err != nil || s.Validate() != nil {
		return time.Time{}
	}
	if s.Every == "hour" {
		// Zones can be offset by half an hour, so use local minutes.
		local := now.In(zone)
		next := now.Add(time.Duration(at.Minute()-local.Minute())*time.Minute - time.Duration(local.Second())*time.Second - time.Duration(local.Nanosecond()))
		if !next.After(now) {
			next = next.Add(time.Hour)
		}
		return next.UTC()
	}
	y, m, d := now.In(zone).Date()
	// At most two months pass until any valid schedule comes.
	for i := range 64 {
		day := time.Date(y, m, d+i, 12, 0, 0, 0, zone)
		switch s.Every {
		case "week":
			if !slices.Contains(s.On, strings.ToLower(day.Weekday().String())) {
				continue
			}
		case "month":
			last := time.Date(day.Year(), day.Month()+1, 0, 12, 0, 0, 0, zone).Day()
			if day.Day() != min(s.Day, last) {
				continue
			}
		}
		next := time.Date(day.Year(), day.Month(), day.Day(), at.Hour(), at.Minute(), 0, 0, zone)
		if next.After(now) {
			return next.UTC()
		}
	}
	return time.Time{}
}

// String is the schedule as a person reads it.
func (s Schedule) String() string {
	zone := s.Timezone
	if zone == "" {
		zone = "UTC"
	}
	var text string
	switch s.Every {
	case "hour":
		_, minute, _ := strings.Cut(s.At, ":")
		text = "every hour at minute " + minute
	case "week":
		text = "every " + strings.Join(s.On, ", ") + " at " + s.At
	case "month":
		text = fmt.Sprintf("on day %d of every month at %s", s.Day, s.At)
	default:
		text = "every day at " + s.At
	}
	return text + " " + zone
}

// ScheduleStatus is the live state of a time trigger.
type ScheduleStatus struct {
	Trigger string `json:"trigger"`
	Agent   string `json:"agent"`
	Paused  bool   `json:"paused,omitempty"`
	NextAt  string `json:"next_at,omitempty"`
	LastAt  string `json:"last_at,omitempty"`
	// SkippedAt is the last time that was left out, because the work of the
	// time before was still open.
	SkippedAt string `json:"skipped_at,omitempty"`
}
type Schedules struct {
	Schedules []ScheduleStatus `json:"schedules"`
}

// RunTrigger sends the message of one time trigger now. Its times do not change.
type RunTrigger struct {
	Trigger string `json:"trigger"`
}
