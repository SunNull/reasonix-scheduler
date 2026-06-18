// Package scheduler implements a per-tab scheduled-task engine for the desktop
// client. Tasks persist in .reasonix/scheduled-tasks.json and fire by injecting a
// prompt into the bound tab's Controller via App.SubmitToTab.
package scheduler

import "time"

// TaskType categorises recurrence.
type TaskType string

const (
	TaskInterval TaskType = "interval" // every N minutes/hours
	TaskDaily    TaskType = "daily"    // at HH:MM each day
	TaskOnce     TaskType = "once"     // one-shot at a specific time
)

// ScheduledTask is the persisted representation of one scheduled prompt.
// It is stored in .reasonix/scheduled-tasks.json alongside config.json.
type ScheduledTask struct {
	ID        string     `json:"id"`
	TabID     string     `json:"tabId"`
	Name      string     `json:"name"`
	Type      TaskType   `json:"type"`
	Pattern   string     `json:"pattern"` // "10m" / "09:00" / "2026-06-20 15:04"
	Prompt    string     `json:"prompt"`
	Enabled   bool       `json:"enabled"`
	NextRun   time.Time  `json:"nextRun"`
	LastRun   *time.Time `json:"lastRun,omitempty"`
	CreatedAt time.Time  `json:"createdAt"`
	UpdatedAt time.Time  `json:"updatedAt"`
}
