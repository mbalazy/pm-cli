package board

import (
	"time"

	"github.com/mbalazy/pm-cli/internal/storage"
)

// The board's ★ marks: the tasks on today's plan. The set is DERIVED from the
// projects' plans (storage.PlanFocus) - `t` on a card toggles the task on
// today (service.ToggleFocus), `T` opens the plan view where the whole week
// is laid out.

// loadFocusPlan re-derives today's focus from the plans. A read failure
// toasts and leaves the last-known marks in place.
func (m *Model) loadFocusPlan() bool {
	fp, err := storage.PlanFocus(m.store, time.Now())
	if err != nil {
		m.showErrorToast("plan", err)
		return false
	}
	m.focusPlan = fp
	m.focusSet = make(map[string]bool, len(fp.Tasks))
	for _, id := range fp.Tasks {
		m.focusSet[id] = true
	}
	return true
}
