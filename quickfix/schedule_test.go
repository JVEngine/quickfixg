package quickfix

import (
	"testing"
	"time"
)

func sched(t *testing.T, kv map[string]string) *Schedule {
	t.Helper()
	s, err := ParseSchedule(func(k string) string { return kv[k] })
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func at(h, m int, wd time.Weekday) time.Time {
	d := time.Date(2024, 1, 7, h, m, 0, 0, time.UTC) // Sunday
	return d.AddDate(0, 0, int(wd))
}

func TestSchedule(t *testing.T) {
	var nilS *Schedule
	if !nilS.IsSessionTime(time.Now()) {
		t.Fatal("nil schedule is always active")
	}
	s := sched(t, map[string]string{"StartTime": "08:00:00", "EndTime": "17:00:00"})
	if !s.IsSessionTime(at(9, 0, 1)) || s.IsSessionTime(at(18, 0, 1)) {
		t.Fatal("daily window")
	}
	o := sched(t, map[string]string{"StartTime": "22:00:00", "EndTime": "06:00:00"})
	if !o.IsSessionTime(at(23, 0, 1)) || !o.IsSessionTime(at(5, 0, 2)) || o.IsSessionTime(at(12, 0, 2)) {
		t.Fatal("overnight window")
	}
	w := sched(t, map[string]string{"StartTime": "08:00:00", "EndTime": "17:00:00", "Weekdays": "Mon,Tue"})
	if !w.IsSessionTime(at(9, 0, time.Monday)) || w.IsSessionTime(at(9, 0, time.Wednesday)) {
		t.Fatal("weekdays")
	}
	wk := sched(t, map[string]string{"StartDay": "sunday", "StartTime": "17:00:00", "EndDay": "friday", "EndTime": "17:00:00"})
	if !wk.IsSessionTime(at(12, 0, time.Wednesday)) || wk.IsSessionTime(at(12, 0, time.Saturday)) || wk.IsSessionTime(at(18, 0, time.Friday)) {
		t.Fatal("weekly window")
	}
	tz := sched(t, map[string]string{"StartTime": "08:00:00", "EndTime": "17:00:00", "TimeZone": "America/New_York"})
	if !tz.IsSessionTime(time.Date(2024, 1, 8, 14, 0, 0, 0, time.UTC)) { // 09:00 NY
		t.Fatal("timezone")
	}
	for _, bad := range []map[string]string{{"StartTime": "08:00:00"}, {"StartTime": "x", "EndTime": "y"}, {"TimeZone": "Nope/Zone", "StartTime": "08:00:00", "EndTime": "09:00:00"}} {
		if _, err := ParseSchedule(func(k string) string { return bad[k] }); err == nil {
			t.Fatalf("expected error for %v", bad)
		}
	}
}

func TestSessionOutsideScheduleDisconnects(t *testing.T) {
	cfg := SessionConfig{ID: SessionID{"FIX.4.4", "S", "C"}, ConnectionType: "acceptor", HeartBtInt: 30,
		Schedule: sched(t, map[string]string{"StartTime": "08:00:00", "EndTime": "17:00:00"})}
	s := NewSession(cfg, newApp(), nil)
	now := at(18, 0, 1)
	s.now = func() time.Time { return now }
	closed := false
	s.Connected(func([]byte) error { return nil }, func() { closed = true })
	if !closed {
		t.Fatal("connection outside schedule must be closed")
	}
}
