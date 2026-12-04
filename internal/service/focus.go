package service

import (
	"errors"
	"fmt"
	"time"

	"github.com/mbalazy/pm-cli/internal/storage"
)

// ToggleFocusInput names the task to add to / remove from today's focus.
type ToggleFocusInput struct {
	TaskID string `json:"task_id"`
}

// ToggleFocusResult is the plan after the toggle.
type ToggleFocusResult struct {
	TaskID  string   `json:"task_id"`
	Focused bool     `json:"focused"`
	Date    string   `json:"date"`
	TaskIDs []string `json:"task_ids"`
}

// ToggleFocus puts the task on today's plan or takes it off - the board's and
// the cockpit's `t` key, over storage.TogglePlanToday. The task must exist in
// some active project (the id is global), otherwise storage.ErrTaskNotFound.
// The result keeps the shape the cockpit reads: whether the task is on today
// now, and the ids of every task that is.
func ToggleFocus(store storage.TaskStore, in ToggleFocusInput) (*ToggleFocusResult, error) {
	if in.TaskID == "" {
		return nil, validation(fmt.Errorf("task_id is required"))
	}
	t, err := findTaskAnywhere(store, in.TaskID)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	focused, err := storage.TogglePlanToday(store, t.Project, t.Meta.ID, now)
	if err != nil {
		return nil, err
	}
	plan, err := storage.PlanFocus(store, now)
	if err != nil {
		return nil, err
	}
	ids := plan.Tasks
	if ids == nil {
		ids = []string{}
	}
	return &ToggleFocusResult{TaskID: in.TaskID, Focused: focused, Date: storage.Today(), TaskIDs: ids}, nil
}

// findTaskAnywhere resolves an exact task id across the active projects.
// storage.ErrTaskNotFound when no project holds it.
func findTaskAnywhere(store storage.TaskStore, id string) (*storage.Task, error) {
	slugs, err := store.ListActiveProjects()
	if err != nil {
		return nil, err
	}
	for _, slug := range slugs {
		t, err := store.FindTaskExact(slug, id)
		if err == nil {
			return t, nil
		}
		if !errors.Is(err, storage.ErrTaskNotFound) {
			return nil, err
		}
	}
	return nil, fmt.Errorf("task %q: %w", id, storage.ErrTaskNotFound)
}
