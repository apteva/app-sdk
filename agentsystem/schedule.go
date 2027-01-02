package agentsystem

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Scheduler is the sender of the message of a time trigger.
const Scheduler = "@schedule"

// Weekdays in the order that people list them.
var Weekdays = []string{"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"}

// Schedule is one instant or a repeating local time. It follows summer time: 09:00 stays 09:00.
type Schedule struct {
	// Once is an RFC 3339 instant with an explicit zone, exclusive of all recurrence fields.
	Once string `json:"once,omitempty" yaml:"once,omitempty"`
	// Every is a number of minutes that divides an hour, or a longer period.
	Every string `json:"every,omitempty" yaml:"every,omitempty" enum:"1m,2m,3m,4m,5m,6m,10m,12m,15m,20m,30m,hour,day,week,month"`
	// On lists the weekdays of a weekly schedule.
	On []string `json:"on,omitempty" yaml:"on,omitempty" enum:"monday,tuesday,wednesday,thursday,friday,saturday,sunday"`
	// Day is the day of a monthly schedule. A shorter month uses its last day.
	Day int `json:"day,omitempty" yaml:"day,omitempty"`
	// At is the local time as HH:MM. An hourly schedule uses only the minutes, and
	// a schedule in minutes has none.
	At string `json:"at,omitempty" yaml:"at,omitempty"`
	// Timezone is an IANA name such as Europe/Paris. Empty means UTC.
	Timezone string `json:"timezone,omitempty" yaml:"timezone,omitempty"`
}

// Minutes is the period of a schedule that runs more often than every hour.
func (s Schedule) Minutes() int {
	n, err := strconv.Atoi(strings.TrimSuffix(s.Every, "m"))
	if err != nil || n < 1 || n > 30 || 60%n != 0 || s.Every != strconv.Itoa(n)+"m" {
		return 0
	}
	return n
}

func (s Schedule) parts() (at time.Time, zone *time.Location, err error) {
	if s.Minutes() > 0 {
		if s.At != "" || s.Timezone != "" {
			return at, nil, errors.New("a schedule in minutes has no at and no timezone")
		}
		return at, time.UTC, nil
	}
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
	if s.Once != "" {
		if s.Every != "" || s.At != "" || s.Timezone != "" || s.Day != 0 || len(s.On) != 0 {
			return errors.New("choose once or a repeating schedule")
		}
		t, err := time.Parse(time.RFC3339, s.Once)
		if err != nil || t.Nanosecond() != 0 || t.Unix() <= 0 {
			return errors.New("once needs an RFC 3339 time with zone and whole seconds after 1970")
		}
		return nil
	}
	if _, _, err := s.parts(); err != nil {
		return err
	}
	if s.Minutes() == 0 && !slices.Contains([]string{"hour", "day", "week", "month"}, s.Every) {
		return errors.New("set every to hour, day, week, month, or minutes that divide an hour, such as 15m")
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
	if s.Once != "" {
		t, err := time.Parse(time.RFC3339, s.Once)
		if err == nil && s.Validate() == nil && t.After(now) {
			return t.UTC()
		}
		return time.Time{}
	}
	at, zone, err := s.parts()
	if err != nil || s.Validate() != nil {
		return time.Time{}
	}
	if n := s.Minutes(); n > 0 {
		period := time.Duration(n) * time.Minute
		return now.UTC().Truncate(period).Add(period)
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
	if s.Once != "" {
		return "once at " + s.Once
	}
	if n := s.Minutes(); n == 1 {
		return "every minute"
	} else if n > 1 {
		return fmt.Sprintf("every %d minutes", n)
	}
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
	WorkID   string    `json:"work_id,omitempty"`
	Due      string    `json:"due,omitempty"`
	Title    string    `json:"title,omitempty"`
	Schedule *Schedule `json:"schedule,omitempty"`
	Trigger  string    `json:"trigger"`
	Agent    string    `json:"agent"`
	Paused   bool      `json:"paused,omitempty"`
	NextAt   string    `json:"next_at,omitempty"`
	LastAt   string    `json:"last_at,omitempty"`
	// SkippedAt is the last time that was left out, because the work of the
	// time before was still open.
	SkippedAt string `json:"skipped_at,omitempty"`
}
type Schedules struct {
	Schedules []ScheduleStatus `json:"schedules"`
}

// RunTrigger sends the message of one time trigger now. A one-time run consumes its slot. Repeating times do not change.
type RunTrigger struct {
	Trigger string `json:"trigger"`
}
