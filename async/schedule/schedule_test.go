package schedule

import (
	"context"
	"testing"
	"time"
)

func TestIntervalAndCronSchedule(t *testing.T) {
	s := New()
	var intervalRuns, cronRuns, rangeRuns int

	s.Every(5*time.Minute, "cleanup", func(context.Context) error {
		intervalRuns++
		return nil
	}).WithoutOverlapping()

	if _, err := s.Cron("*/15 * * * *", "report", func(context.Context) error {
		cronRuns++
		return nil
	}); err != nil {
		t.Fatalf("Cron: %v", err)
	}

	if _, err := s.Cron("0,30 9-17 * * 1-5", "business", func(context.Context) error {
		rangeRuns++
		return nil
	}); err != nil {
		t.Fatalf("Cron range: %v", err)
	}

	// Monday 2026-12-07 10:00 UTC -> weekday 1, hour 10, min 0 (all 3 match).
	t0 := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	if err := s.RunDue(context.Background(), t0); err != nil {
		t.Fatalf("RunDue(t0): %v", err)
	}
	if intervalRuns != 1 || cronRuns != 1 || rangeRuns != 1 {
		t.Fatalf("at t0: (%d, %d, %d), want (1, 1, 1)", intervalRuns, cronRuns, rangeRuns)
	}

	// 5 minutes later: interval runs again, cron (*/15) and business (0,30) do not.
	if err := s.RunDue(context.Background(), t0.Add(5*time.Minute)); err != nil {
		t.Fatalf("RunDue(t0+5m): %v", err)
	}
	if intervalRuns != 2 || cronRuns != 1 || rangeRuns != 1 {
		t.Fatalf("at t0+5m: (%d, %d, %d), want (2, 1, 1)", intervalRuns, cronRuns, rangeRuns)
	}

	// 15 minutes later: interval and */15 run, business (0,30) does not.
	if err := s.RunDue(context.Background(), t0.Add(15*time.Minute)); err != nil {
		t.Fatalf("RunDue(t0+15m): %v", err)
	}
	if intervalRuns != 3 || cronRuns != 2 || rangeRuns != 1 {
		t.Fatalf("at t0+15m: (%d, %d, %d), want (3, 2, 1)", intervalRuns, cronRuns, rangeRuns)
	}
}

func TestParseCron_MacrosAndNextFire(t *testing.T) {
	base := time.Date(2026, 12, 24, 3, 15, 30, 0, time.UTC)
	cases := []struct {
		spec string
		want time.Time
	}{
		{"@hourly", time.Date(2026, 12, 24, 4, 0, 0, 0, time.UTC)},
		{"@daily", time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)},
		{"@every 30s", base.Add(30 * time.Second)},
	}
	for _, tc := range cases {
		expr, err := ParseCron(tc.spec)
		if err != nil {
			t.Fatalf("ParseCron(%q): %v", tc.spec, err)
		}
		if got := expr.NextFire(base); !got.Equal(tc.want) {
			t.Errorf("ParseCron(%q).NextFire = %v, want %v", tc.spec, got, tc.want)
		}
	}
	if _, err := ParseCron("@every 100ms"); err == nil {
		t.Fatal("expected error for sub-second @every")
	}
}
