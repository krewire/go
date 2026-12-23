package schedule

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

const maxCronIterations = 50000

// CronExpr is a parsed 5-field cron expression: minute, hour, day-of-month,
// month, day-of-week (0 = Sunday, 7 accepted as Sunday). Fields support "*",
// exact values, lists ("a,b"), ranges ("a-b"), and steps ("*/n", "a-b/n").
type CronExpr struct {
	every   time.Duration
	minute  [60]bool
	hour    [24]bool
	dom     [32]bool
	mon     [13]bool
	dow     [8]bool
	domStar bool
	dowStar bool
	spec    string
}

// ParseCron compiles a 5-field cron expression, standard macro (@hourly, @daily,
// @midnight, @weekly, @monthly), or @every <duration> into a CronExpr.
func ParseCron(spec string) (*CronExpr, error) {
	trimmed := strings.TrimSpace(spec)
	switch trimmed {
	case "@hourly":
		trimmed = "0 * * * *"
	case "@daily", "@midnight":
		trimmed = "0 0 * * *"
	case "@weekly":
		trimmed = "0 0 * * 0"
	case "@monthly":
		trimmed = "0 0 1 * *"
	}
	if strings.HasPrefix(trimmed, "@every ") {
		d, err := time.ParseDuration(strings.TrimSpace(strings.TrimPrefix(trimmed, "@every ")))
		if err != nil || d < time.Second {
			return nil, fmt.Errorf("schedule: cron %q: invalid @every duration", spec)
		}
		return &CronExpr{every: d, spec: spec}, nil
	}

	fields := strings.Fields(trimmed)
	if len(fields) != 5 {
		return nil, fmt.Errorf("schedule: cron %q: want 5 fields, got %d", spec, len(fields))
	}
	s := &CronExpr{spec: spec}
	if err := parseCronField(fields[0], 0, 59, s.minute[:]); err != nil {
		return nil, fmt.Errorf("schedule: cron %q: minute: %w", spec, err)
	}
	if err := parseCronField(fields[1], 0, 23, s.hour[:]); err != nil {
		return nil, fmt.Errorf("schedule: cron %q: hour: %w", spec, err)
	}
	if err := parseCronField(fields[2], 1, 31, s.dom[:]); err != nil {
		return nil, fmt.Errorf("schedule: cron %q: day-of-month: %w", spec, err)
	}
	if err := parseCronField(fields[3], 1, 12, s.mon[:]); err != nil {
		return nil, fmt.Errorf("schedule: cron %q: month: %w", spec, err)
	}
	if err := parseCronDOW(fields[4], s.dow[:]); err != nil {
		return nil, fmt.Errorf("schedule: cron %q: day-of-week: %w", spec, err)
	}
	s.domStar = strings.HasPrefix(fields[2], "*")
	s.dowStar = strings.HasPrefix(fields[4], "*")
	return s, nil
}

// String returns the original cron specification.
func (s *CronExpr) String() string { return s.spec }

// Matches reports whether t matches the cron schedule.
func (s *CronExpr) Matches(t time.Time) bool {
	return s.mon[t.Month()] &&
		s.dayMatches(t) &&
		s.hour[t.Hour()] &&
		s.minute[t.Minute()]
}

// NextFire returns the first matching instant strictly after after, in after's
// location, or the zero Time when no match exists within its bounded search horizon.
func (s *CronExpr) NextFire(after time.Time) time.Time {
	if s.every > 0 {
		return after.Add(s.every)
	}
	t := after.Add(time.Minute)
	t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), 0, 0, after.Location())
	for i := 0; i < maxCronIterations; i++ {
		if !s.mon[t.Month()] {
			t = time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, t.Location())
			continue
		}
		if !s.dayMatches(t) {
			t = time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, t.Location())
			continue
		}
		if !s.hour[t.Hour()] {
			t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour()+1, 0, 0, 0, t.Location())
			continue
		}
		if s.minute[t.Minute()] {
			return t
		}
		t = t.Add(time.Minute)
	}
	return time.Time{}
}

func (s *CronExpr) dayMatches(t time.Time) bool {
	domOK := s.dom[t.Day()]
	dowOK := s.dow[int(t.Weekday())]
	switch {
	case s.domStar && s.dowStar:
		return true
	case s.domStar:
		return dowOK
	case s.dowStar:
		return domOK
	default:
		return domOK || dowOK
	}
}

func parseCronField(field string, min, max int, set []bool) error {
	mark := func(v int) error {
		if v < min || v > max {
			return fmt.Errorf("value %d out of range [%d,%d]", v, min, max)
		}
		set[v] = true
		return nil
	}
	for _, term := range strings.Split(field, ",") {
		base, step := term, 1
		if i := strings.Index(term, "/"); i >= 0 {
			base = term[:i]
			n, err := strconv.Atoi(term[i+1:])
			if err != nil || n < 1 {
				return fmt.Errorf("bad step in %q", term)
			}
			step = n
		}
		lo, hi := min, max
		switch {
		case base == "*":
		case strings.Contains(base, "-"):
			bounds := strings.SplitN(base, "-", 2)
			a, errA := strconv.Atoi(bounds[0])
			b, errB := strconv.Atoi(bounds[1])
			if errA != nil || errB != nil || a > b {
				return fmt.Errorf("bad range in %q", term)
			}
			lo, hi = a, b
		default:
			v, err := strconv.Atoi(base)
			if err != nil {
				return fmt.Errorf("bad value in %q", term)
			}
			lo, hi = v, v
		}
		for v := lo; v <= hi; v += step {
			if err := mark(v); err != nil {
				return err
			}
		}
	}
	return nil
}

func parseCronDOW(field string, set []bool) error {
	if err := parseCronField(field, 0, 7, set); err != nil {
		return err
	}
	set[0] = set[0] || set[7]
	set[7] = false
	return nil
}
