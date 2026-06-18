package main

import "reasonix/desktop/scheduler"

// --- Scheduled-task Wails bindings ---
//
// These thin wrapper methods on *App delegate to the scheduler. They exist in the
// main package so Wails can bind them; the scheduler package itself has no Wails
// dependency.

// GetScheduledTasks returns all scheduled tasks for a tab.
func (a *App) GetScheduledTasks(tabID string) []scheduler.TaskView {
	if a.sched == nil {
		return nil
	}
	return a.sched.ForTabView(tabID)
}

// AddScheduledTask creates a new scheduled task.
func (a *App) AddScheduledTask(in scheduler.TaskInput) (scheduler.TaskView, error) {
	if a.sched == nil {
		return scheduler.TaskView{}, nil
	}
	return a.sched.AddView(in)
}

// UpdateScheduledTask replaces an existing task.
func (a *App) UpdateScheduledTask(in scheduler.TaskInput) (scheduler.TaskView, error) {
	if a.sched == nil {
		return scheduler.TaskView{}, nil
	}
	return a.sched.UpdateView(in)
}

// DeleteScheduledTask removes a task by ID.
func (a *App) DeleteScheduledTask(taskID string) error {
	if a.sched == nil {
		return nil
	}
	return a.sched.Delete(taskID)
}

// ToggleScheduledTask enables or disables a task.
func (a *App) ToggleScheduledTask(taskID string, enabled bool) error {
	if a.sched == nil {
		return nil
	}
	return a.sched.Toggle(taskID, enabled)
}

// GetScheduledNextRun returns the soonest upcoming run time for a tab's tasks.
func (a *App) GetScheduledNextRun(tabID string) string {
	if a.sched == nil {
		return ""
	}
	return a.sched.NextRunForTab(tabID)
}
