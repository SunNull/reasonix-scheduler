package scheduler

import (
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"reasonix/internal/config"
)

const (
	taskFilePath = "scheduled-tasks.json"
	checkTick    = 5 * time.Second
)

// Scheduler manages scheduled tasks: persistence, timing, and injection into the
// bound tab's Controller via SubmitToTab. It is designed to run as a single
// background goroutine (goSafe) within the desktop App.
type Scheduler struct {
	mu     sync.Mutex
	path   string
	tasks  []ScheduledTask
	logger *slog.Logger
	submit func(tabID, prompt string)
	stopCh chan struct{}
}

// New creates a Scheduler that persists to .reasonix/scheduled-tasks.json and
// injects prompts through the submit callback (typically App.SubmitToTab).
func New(submit func(tabID, prompt string)) *Scheduler {
	return &Scheduler{
		path:   filepath.Join(filepath.Dir(config.UserConfigPath()), taskFilePath),
		submit: submit,
		logger: slog.Default().With("component", "scheduler"),
		stopCh: make(chan struct{}),
	}
}

// Load reads the persisted task list. It is safe to call multiple times; on
// file-not-found or parse error it initialises an empty slice and only returns
// an error when the file exists but is unreadable JSON.
func (s *Scheduler) Load() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			s.tasks = nil
			return nil
		}
		return err
	}
	var store struct {
		Version int              `json:"version"`
		Tasks   []ScheduledTask  `json:"tasks"`
	}
	if err := json.Unmarshal(data, &store); err != nil {
		s.logger.Warn("scheduler: corrupt task file, starting empty", "path", s.path, "err", err)
		s.tasks = nil
		return nil
	}
	s.tasks = store.Tasks
	s.logger.Info("scheduler: loaded tasks", "count", len(s.tasks))
	return nil
}

// Save writes the current task list atomically (tmp + rename).
func (s *Scheduler) Save() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveLocked()
}

func (s *Scheduler) saveLocked() error {
	store := struct {
		Version int              `json:"version"`
		Tasks   []ScheduledTask  `json:"tasks"`
	}{Version: 1, Tasks: s.tasks}
	if store.Tasks == nil {
		store.Tasks = []ScheduledTask{}
	}

	tmp := s.path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	if err := enc.Encode(store); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	f.Close()
	return os.Rename(tmp, s.path)
}

// Run starts the scheduler loop. It blocks until Stop is called. Designed to be
// launched via goSafe.
func (s *Scheduler) Run() {
	if err := s.Load(); err != nil {
		s.logger.Error("scheduler: load failed", "err", err)
	}
	ticker := time.NewTicker(checkTick)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			s.check()
		case <-s.stopCh:
			s.logger.Info("scheduler: stopped")
			return
		}
	}
}

// Stop gracefully shuts down the scheduler loop.
func (s *Scheduler) Stop() {
	close(s.stopCh)
}

// check walks all enabled tasks and injects prompts for any whose NextRun has
// passed.
func (s *Scheduler) check() {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	dirty := false
	for i := range s.tasks {
		t := &s.tasks[i]
		if !t.Enabled || now.Before(t.NextRun) {
			continue
		}
		if t.TabID != "" && s.submit != nil {
			s.submit(t.TabID, "[定时任务] "+t.Name+"\n\n"+t.Prompt)
		}
		lastRun := now
		t.LastRun = &lastRun
		t.NextRun = computeNextRun(t.Type, t.Pattern, now)
		dirty = true
	}
	if dirty {
		// Best-effort save — a failure here shouldn't crash the loop.
		if err := s.saveLocked(); err != nil {
			s.logger.Error("scheduler: save failed after check", "err", err)
		}
	}
}

// computeNextRun returns the next time a task should fire, given its type and
// pattern. For interval tasks it is now+pattern; for daily it is the next
// occurrence of HH:MM; for once it returns zero (the task fires and stays in the
// past until the user toggles or deletes it).
func computeNextRun(typ TaskType, pattern string, now time.Time) time.Time {
	switch typ {
	case TaskInterval:
		d, err := time.ParseDuration(pattern)
		if err != nil {
			return now.Add(24 * time.Hour) // fallback: retry tomorrow
		}
		return now.Add(d)
	case TaskDaily:
		t, err := time.Parse("15:04", pattern)
		if err != nil {
			return now.Add(24 * time.Hour)
		}
		next := time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), 0, 0, now.Location())
		if !next.After(now) {
			next = next.Add(24 * time.Hour)
		}
		return next
	case TaskOnce:
		// One-shot tasks don't reschedule — NextRun stays in the past until the
		// user toggles them off or deletes them.
		return now.Add(100 * 365 * 24 * time.Hour) // far-future sentinel
	default:
		return now.Add(24 * time.Hour)
	}
}

// --- thread-safe accessors for the Wails API layer ---

// All returns a copy of the task list.
func (s *Scheduler) All() []ScheduledTask {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]ScheduledTask, len(s.tasks))
	copy(out, s.tasks)
	return out
}

// ForTab returns tasks belonging to a given tab.
func (s *Scheduler) ForTab(tabID string) []ScheduledTask {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []ScheduledTask
	for _, t := range s.tasks {
		if t.TabID == tabID {
			out = append(out, t)
		}
	}
	return out
}

// Add inserts a new task and persists.
func (s *Scheduler) Add(t ScheduledTask) error {
	s.mu.Lock()
	s.tasks = append(s.tasks, t)
	err := s.saveLocked()
	s.mu.Unlock()
	return err
}

// Update replaces a task by ID.
func (s *Scheduler) Update(t ScheduledTask) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.tasks {
		if s.tasks[i].ID == t.ID {
			if !t.CreatedAt.IsZero() {
				s.tasks[i] = t
			} else {
				// preserve original CreatedAt
				t.CreatedAt = s.tasks[i].CreatedAt
				s.tasks[i] = t
			}
			return s.saveLocked()
		}
	}
	return nil
}

// Delete removes a task by ID.
func (s *Scheduler) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.tasks {
		if s.tasks[i].ID == id {
			s.tasks = append(s.tasks[:i], s.tasks[i+1:]...)
			return s.saveLocked()
		}
	}
	return nil
}

// Toggle enables or disables a task by ID, recomputing NextRun when re-enabled.
func (s *Scheduler) Toggle(id string, enabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.tasks {
		if s.tasks[i].ID == id {
			s.tasks[i].Enabled = enabled
			if enabled {
				s.tasks[i].NextRun = computeNextRun(s.tasks[i].Type, s.tasks[i].Pattern, time.Now())
			}
			return s.saveLocked()
		}
	}
	return nil
}
