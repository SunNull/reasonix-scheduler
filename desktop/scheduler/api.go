package scheduler

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

// These methods are attached to App via Wails binding. They are thin wrappers
// around the Scheduler's internal methods that add validation and convert
// between the frontend JSON types and the internal ScheduledTask struct.

// ---------- public types (mirrored in frontend types.ts) ----------

// TaskView is the frontend-facing view of a ScheduledTask. It omits internal
// fields and converts time.Time to ISO 8601 strings.
type TaskView struct {
	ID        string  `json:"id"`
	TabID     string  `json:"tabId"`
	Name      string  `json:"name"`
	Type      string  `json:"type"`
	Pattern   string  `json:"pattern"`
	Prompt    string  `json:"prompt"`
	Enabled   bool    `json:"enabled"`
	NextRun   string  `json:"nextRun"`
	LastRun   string  `json:"lastRun,omitempty"`
	CreatedAt string  `json:"createdAt"`
	UpdatedAt string  `json:"updatedAt"`
}

// TaskInput is the payload the frontend sends to create or update a task.
type TaskInput struct {
	ID      string `json:"id,omitempty"`
	TabID   string `json:"tabId"`
	Name    string `json:"name"`
	Type    string `json:"type"`
	Pattern string `json:"pattern"`
	Prompt  string `json:"prompt"`
	Enabled bool   `json:"enabled"`
}

// ---------- Public methods used by the main package Wails wrappers ----------

// ForTabView returns a tab's tasks as frontend views.
func (s *Scheduler) ForTabView(tabID string) []TaskView {
	tasks := s.ForTab(tabID)
	out := make([]TaskView, 0, len(tasks))
	for _, t := range tasks {
		out = append(out, toView(t))
	}
	return out
}

// AddView validates and creates a task, returning the view.
func (s *Scheduler) AddView(in TaskInput) (TaskView, error) {
	return s.App().AddScheduledTask(in)
}

// UpdateView validates and replaces a task, returning the view.
func (s *Scheduler) UpdateView(in TaskInput) (TaskView, error) {
	return s.App().UpdateScheduledTask(in)
}

// NextRunForTab returns the soonest NextRun for a tab (ISO 8601 string).
func (s *Scheduler) NextRunForTab(tabID string) string {
	return s.App().GetScheduledNextRun(tabID)
}

// ---------- App-bound methods ----------

// GetScheduledTasks returns all tasks for a given tab.
func (a *schedulerApp) GetScheduledTasks(tabID string) []TaskView {
	tasks := a.s.ForTab(tabID)
	out := make([]TaskView, 0, len(tasks))
	for _, t := range tasks {
		out = append(out, toView(t))
	}
	return out
}

// AddScheduledTask creates a new task.
func (a *schedulerApp) AddScheduledTask(in TaskInput) (TaskView, error) {
	if err := validateInput(in); err != nil {
		return TaskView{}, err
	}
	now := time.Now()
	id := newID()
	t := ScheduledTask{
		ID:        id,
		TabID:     in.TabID,
		Name:      in.Name,
		Type:      TaskType(in.Type),
		Pattern:   in.Pattern,
		Prompt:    in.Prompt,
		Enabled:   in.Enabled,
		NextRun:   computeNextRun(TaskType(in.Type), in.Pattern, now),
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := a.s.Add(t); err != nil {
		return TaskView{}, fmt.Errorf("save task: %w", err)
	}
	return toView(t), nil
}

// UpdateScheduledTask replaces an existing task.
func (a *schedulerApp) UpdateScheduledTask(in TaskInput) (TaskView, error) {
	if in.ID == "" {
		return TaskView{}, fmt.Errorf("missing id")
	}
	if err := validateInput(in); err != nil {
		return TaskView{}, err
	}
	now := time.Now()
	t := ScheduledTask{
		ID:        in.ID,
		TabID:     in.TabID,
		Name:      in.Name,
		Type:      TaskType(in.Type),
		Pattern:   in.Pattern,
		Prompt:    in.Prompt,
		Enabled:   in.Enabled,
		NextRun:   computeNextRun(TaskType(in.Type), in.Pattern, now),
		CreatedAt: time.Time{}, // Scheduler.Update preserves the original
		UpdatedAt: now,
	}
	if err := a.s.Update(t); err != nil {
		return TaskView{}, fmt.Errorf("save task: %w", err)
	}
	return toView(t), nil
}

// DeleteScheduledTask removes a task.
func (a *schedulerApp) DeleteScheduledTask(taskID string) error {
	if taskID == "" {
		return fmt.Errorf("missing id")
	}
	return a.s.Delete(taskID)
}

// ToggleScheduledTask enables or disables a task.
func (a *schedulerApp) ToggleScheduledTask(taskID string, enabled bool) error {
	if taskID == "" {
		return fmt.Errorf("missing id")
	}
	return a.s.Toggle(taskID, enabled)
}

// GetScheduledNextRun returns the soonest NextRun across a tab's tasks (ISO 8601
// or empty string if no enabled tasks exist).
func (a *schedulerApp) GetScheduledNextRun(tabID string) string {
	tasks := a.s.ForTab(tabID)
	var soonest time.Time
	for _, t := range tasks {
		if !t.Enabled {
			continue
		}
		if soonest.IsZero() || t.NextRun.Before(soonest) {
			soonest = t.NextRun
		}
	}
	if soonest.IsZero() {
		return ""
	}
	return soonest.UTC().Format(time.RFC3339)
}

// ---------- helpers ----------

// schedulerApp bridges the Wails-bound App to the Scheduler. It is embedded in
// App via a field so the bound methods don't need the full App import.
type schedulerApp struct {
	s *Scheduler
}

func (s *Scheduler) App() *schedulerApp {
	return &schedulerApp{s: s}
}

func newID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func validateInput(in TaskInput) error {
	if strings.TrimSpace(in.Name) == "" {
		return fmt.Errorf("name is required")
	}
	if strings.TrimSpace(in.Prompt) == "" {
		return fmt.Errorf("prompt is required")
	}
	switch in.Type {
	case "interval", "daily", "once":
	default:
		return fmt.Errorf("type must be interval, daily, or once")
	}
	if strings.TrimSpace(in.TabID) == "" {
		return fmt.Errorf("tabId is required")
	}
	return nil
}

func toView(t ScheduledTask) TaskView {
	v := TaskView{
		ID:        t.ID,
		TabID:     t.TabID,
		Name:      t.Name,
		Type:      string(t.Type),
		Pattern:   t.Pattern,
		Prompt:    t.Prompt,
		Enabled:   t.Enabled,
		NextRun:   t.NextRun.UTC().Format(time.RFC3339),
		CreatedAt: t.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt: t.UpdatedAt.UTC().Format(time.RFC3339),
	}
	if t.LastRun != nil {
		v.LastRun = t.LastRun.UTC().Format(time.RFC3339)
	}
	return v
}
