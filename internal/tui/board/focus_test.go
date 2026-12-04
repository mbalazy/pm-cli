package board

import (
	"testing"
	"time"

	"github.com/mbalazy/pm-cli/internal/storage"
)

func focusFixture(t *testing.T) *Model {
	t.Helper()
	return newBoardModel(t,
		&storage.Task{Meta: storage.TaskMeta{ID: "p-1", Title: "A", Status: storage.StatusTodo}},
		&storage.Task{Meta: storage.TaskMeta{ID: "p-2", Title: "B", Status: storage.StatusDoing}},
		&storage.Task{Meta: storage.TaskMeta{ID: "p-3", Title: "C", Status: storage.StatusDone}},
	)
}

// The board's ★ marks are derived from the plan: the tasks on today's plan,
// re-read on every reload.
func TestFocusMarksComeFromTodaysPlan(t *testing.T) {
	m := focusFixture(t)
	if len(m.focusSet) != 0 {
		t.Fatalf("nothing planned = no marks, got %v", m.focusSet)
	}
	if _, err := storage.TogglePlanToday(m.store, "p", "p-2", time.Now()); err != nil {
		t.Fatal(err)
	}
	m.reload()
	if !m.focusSet["p-2"] || len(m.focusSet) != 1 || !m.focusPlan.Contains("p-2") {
		t.Errorf("focus after reload = %v / %+v", m.focusSet, m.focusPlan)
	}

	// t on the board is the same toggle.
	m.boardToggleFocus(m.tasks[0])
	id := m.tasks[0].Meta.ID
	if !m.focusSet[id] {
		t.Errorf("t must put %s on today's plan: %v (toast %q)", id, m.focusSet, m.toastMsg)
	}
	m.boardToggleFocus(m.tasks[0])
	if m.focusSet[id] {
		t.Errorf("t twice must take %s off again: %v", id, m.focusSet)
	}
}
