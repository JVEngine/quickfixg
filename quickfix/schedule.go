package quickfix

import (
	"fmt"
	"strings"
	"time"
)

// Schedule defines when a session is active (StartTime/EndTime/StartDay/EndDay/Weekdays/TimeZone).
type Schedule struct {
	loc        *time.Location
	startSec   int // seconds since midnight
	endSec     int
	startDay   int // -1 when unset
	endDay     int
	weekdays   map[time.Weekday]bool
	always     bool
	nonStop    bool
	crossesDay bool
}

var dayNames = map[string]time.Weekday{
	"sunday": time.Sunday, "monday": time.Monday, "tuesday": time.Tuesday, "wednesday": time.Wednesday,
	"thursday": time.Thursday, "friday": time.Friday, "saturday": time.Saturday,
	"sun": time.Sunday, "mon": time.Monday, "tue": time.Tuesday, "wed": time.Wednesday,
	"thu": time.Thursday, "fri": time.Friday, "sat": time.Saturday,
}

func parseDay(s string) (time.Weekday, error) {
	d, ok := dayNames[strings.ToLower(strings.TrimSpace(s))]
	if !ok {
		return 0, fmt.Errorf("invalid day %q", s)
	}
	return d, nil
}

func parseClock(s string) (int, error) {
	t, err := time.Parse("15:04:05", strings.TrimSpace(s))
	if err != nil {
		return 0, fmt.Errorf("invalid time %q (want HH:MM:SS)", s)
	}
	return t.Hour()*3600 + t.Minute()*60 + t.Second(), nil
}

// ParseSchedule builds a schedule; returns nil (always active) when StartTime and EndTime are unset.
func ParseSchedule(get func(string) string) (*Schedule, error) {
	st, et := get("StartTime"), get("EndTime")
	if st == "" && et == "" && get("StartDay") == "" && get("EndDay") == "" && get("Weekdays") == "" {
		return nil, nil
	}
	s := &Schedule{startDay: -1, endDay: -1, loc: time.UTC}
	if tz := get("TimeZone"); tz != "" {
		l, err := time.LoadLocation(tz)
		if err != nil {
			return nil, fmt.Errorf("invalid TimeZone %q: %w", tz, err)
		}
		s.loc = l
	}
	if (st == "") != (et == "") {
		return nil, fmt.Errorf("StartTime and EndTime must be set together")
	}
	if st == "" {
		s.nonStop = true
	} else {
		var err error
		if s.startSec, err = parseClock(st); err != nil {
			return nil, err
		}
		if s.endSec, err = parseClock(et); err != nil {
			return nil, err
		}
	}
	if v := get("StartDay"); v != "" {
		d, err := parseDay(v)
		if err != nil {
			return nil, err
		}
		s.startDay = int(d)
	}
	if v := get("EndDay"); v != "" {
		d, err := parseDay(v)
		if err != nil {
			return nil, err
		}
		s.endDay = int(d)
	}
	if (s.startDay >= 0) != (s.endDay >= 0) {
		return nil, fmt.Errorf("StartDay and EndDay must be set together")
	}
	if v := get("Weekdays"); v != "" {
		if s.startDay >= 0 {
			return nil, fmt.Errorf("Weekdays cannot be combined with StartDay/EndDay")
		}
		s.weekdays = map[time.Weekday]bool{}
		for _, p := range strings.Split(v, ",") {
			d, err := parseDay(p)
			if err != nil {
				return nil, err
			}
			s.weekdays[d] = true
		}
	}
	return s, nil
}

// IsSessionTime reports whether t falls inside the schedule.
func (s *Schedule) IsSessionTime(t time.Time) bool {
	if s == nil {
		return true
	}
	t = t.In(s.loc)
	sec := t.Hour()*3600 + t.Minute()*60 + t.Second()
	if s.startDay >= 0 {
		// weekly session: map to seconds since start of week
		week := int(t.Weekday())*86400 + sec
		start := s.startDay*86400 + s.startSec
		end := s.endDay*86400 + s.endSec
		if s.nonStop {
			start, end = s.startDay*86400, s.endDay*86400+86399
		}
		if start <= end {
			return week >= start && week <= end
		}
		return week >= start || week <= end
	}
	if s.weekdays != nil && !s.weekdays[t.Weekday()] {
		// a session running past midnight belongs to the previous weekday
		if s.nonStop || s.startSec <= s.endSec || sec > s.endSec || !s.weekdays[(t.Weekday()+6)%7] {
			return false
		}
		return true
	}
	if s.nonStop || s.startSec == s.endSec {
		return true
	}
	if s.startSec < s.endSec {
		return sec >= s.startSec && sec <= s.endSec
	}
	if s.weekdays != nil && sec <= s.endSec && !s.weekdays[(t.Weekday()+6)%7] {
		return false
	}
	return sec >= s.startSec || sec <= s.endSec
}
