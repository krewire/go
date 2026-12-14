package worker

import "github.com/krewire/krewire/schedule"

// Schedule is an alias for schedule.CronExpr, preserving backwards compatibility
// while sharing a single cron parser and matcher across the repository.
type Schedule = schedule.CronExpr

// ParseCron compiles a 5-field cron expression into a Schedule.
func ParseCron(spec string) (*Schedule, error) {
	return schedule.ParseCron(spec)
}
