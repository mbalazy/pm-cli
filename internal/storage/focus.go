package storage

import (
	"time"
)

// FocusPlan is "what is on for today" as the surfaces that predate the plan
// read it: a day and an ordered list of task ids (the attention queue's focus
// section, pm_context's focus_tasks, the cockpit's /api/focus, the board's ★).
//
// It used to be a file of its own (focus.yaml, a hand-kept list of task ids
// for one day). It is now DERIVED from the plan (plan.go): the tasks linked
// from the open plan items that stand on today. One place says what today
// holds, and an item that is not a task - a meeting, a ticket - can stand on
// today as well, which the old list could not hold. An old focus.yaml is
// simply no longer read.
type FocusPlan struct {
	Date  string   `yaml:"date"`
	Tasks []string `yaml:"tasks,omitempty"`
}

// PlanFocus derives today's focus from the plans of every active project:
// the task ids of the open, task-linked items whose day is now's day, in the
// plan view's order. Date is today when there is at least one, else empty.
func PlanFocus(store TaskStore, now time.Time) (FocusPlan, error) {
	v, err := BuildPlanView(store, PlanViewOptions{Now: now})
	if err != nil {
		return FocusPlan{}, err
	}
	var fp FocusPlan
	seen := map[string]bool{}
	for _, r := range v.Rows {
		if !r.OnDay(v.Today) || r.Status != PlanOpen || r.Task == "" || seen[r.Task] {
			continue
		}
		seen[r.Task] = true
		fp.Tasks = append(fp.Tasks, r.Task)
	}
	if len(fp.Tasks) > 0 {
		fp.Date = v.Today
	}
	return fp, nil
}

// TogglePlanToday puts a task on today's plan or takes it off - the board's
// and the cockpit's `t`. On: an open item already linked to the task is moved
// to today, else a new task-linked item is added. Off: the item goes back to
// "this week, no day"; one that was only ever a bare link made by this toggle
// (no text of its own, never moved) is removed, so toggling twice leaves no
// trace. Self-locking; never call it while holding LockProject.
func TogglePlanToday(store TaskStore, slug, taskID string, now time.Time) (focused bool, err error) {
	release, err := store.LockProject(slug)
	if err != nil {
		return false, err
	}
	defer release()
	dir := store.ProjectDir(slug)
	pf, err := ReadPlan(dir)
	if err != nil {
		return false, err
	}
	today := now.Format(stampDateLayout)
	var linked *PlanItem
	for i := range pf.Items {
		it := &pf.Items[i]
		if it.Task != taskID || it.Status != PlanOpen {
			continue
		}
		if f, t, ok := PlanWhenRange(it.When, nil); ok && planOnDay(it.When, f, t, now) {
			// Off.
			if it.Text == "" && it.Moves == 0 && it.Created == today {
				pf.Items = append(pf.Items[:i], pf.Items[i+1:]...)
			} else {
				it.When = isoWeekString(now)
			}
			return false, WritePlan(dir, pf)
		}
		if linked == nil {
			linked = it
		}
	}
	if linked != nil {
		var windows []PlanWindow
		if p, perr := store.GetProject(slug); perr == nil && p.Plan != nil {
			windows = p.Plan.Windows
		}
		if err := linked.SetWhen(today, windows); err != nil {
			return false, err
		}
	} else if _, err := pf.Add(PlanItem{Task: taskID, When: today}, now); err != nil {
		return false, err
	}
	return true, WritePlan(dir, pf)
}

// Contains reports whether the task is on the plan.
func (fp *FocusPlan) Contains(id string) bool {
	for _, t := range fp.Tasks {
		if t == id {
			return true
		}
	}
	return false
}

// planOnDay: does a when that is a day, or several days, cover now's day.
func planOnDay(when string, from, to, now time.Time) bool {
	if !planDayRe.MatchString(when) && !planSpanRe.MatchString(when) {
		return false
	}
	day := now.Format(stampDateLayout)
	return from.Format(stampDateLayout) <= day && day <= to.Format(stampDateLayout)
}
