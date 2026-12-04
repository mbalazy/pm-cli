package service

import (
	"fmt"
	"strings"
	"time"

	"github.com/mbalazy/pm-cli/internal/storage"
)

// The plan's service surface (see internal/storage/plan.go): what the user
// intends to do, placed in windows of time. The parameter descriptions are
// part of the agent contract - they carry the window grammar and the "an item
// is not a task" rule, because the description is what an agent reads at the
// moment it decides what to write.

// PlanAddInput is the argument set of pm_plan_add.
type PlanAddInput struct {
	Project string   `json:"project" jsonschema:"Project slug or prefix"`
	Text    string   `json:"text,omitempty" jsonschema:"The item, one line: a ticket, a merge request, a meeting, anything to do. May be omitted when task is given - the task's title is shown then."`
	When    string   `json:"when,omitempty" jsonschema:"The window: today, tomorrow, a weekday of this week (mon, tue ... sun), week (this week - the default), next (next week), month, next-month, later, a day YYYY-MM-DD, several days in a row as <day>..<day> (mon..wed, 2026-12-07..2026-12-09), an ISO week YYYY-Www, a month YYYY-MM, or @<name> for a window the project defines (a sprint)"`
	Task    string   `json:"task,omitempty" jsonschema:"A pm task of this project the item stands for (id or search query). The item reads as done once that task is done."`
	Refs    []string `json:"refs,omitempty" jsonschema:"References - a ticket key, a merge request, a URL"`
	Kind    string   `json:"kind,omitempty" jsonschema:"todo (default) or date - a fixed point in time such as the end of a sprint, a demo, a day off; a date needs when as a day and is never done or overdue"`
}

// PlanUpdateInput is the argument set of pm_plan_update. Every field but
// project and id is optional: omit to keep.
type PlanUpdateInput struct {
	Project string   `json:"project" jsonschema:"Project slug or prefix"`
	ID      string   `json:"id" jsonschema:"The item's id within the project (p7, or just 7)"`
	Text    *string  `json:"text,omitempty" jsonschema:"New text. Omit to keep."`
	When    *string  `json:"when,omitempty" jsonschema:"Move the item to another window (same values as pm_plan_add's when). Moving it later is counted on the item (moves). Omit to keep."`
	Status  *string  `json:"status,omitempty" jsonschema:"open, done or dropped. Omit to keep."`
	Task    *string  `json:"task,omitempty" jsonschema:"Link a pm task (id or search query); an empty string unlinks. Omit to keep."`
	Refs    []string `json:"refs,omitempty" jsonschema:"References to ADD (existing ones are kept)"`
}

// PlanListInput is the argument set of pm_plan_list.
type PlanListInput struct {
	Project string `json:"project,omitempty" jsonschema:"Project slug or prefix. Omit for every active project at once."`
	Week    string `json:"week,omitempty" jsonschema:"Which week to view: omit for the current one, next for the next, or any day YYYY-MM-DD / ISO week YYYY-Www inside the wanted week"`
}

// PlanItemResult reports one item after a write.
type PlanItemResult struct {
	Project string           `json:"project"`
	Item    storage.PlanItem `json:"item"`
	// Window words the item's window ("Wed 9.12", "7-13.12", "Sprint 27").
	Window string `json:"window"`
	Note   string `json:"note,omitempty"`
}

// PlanListResult is the view of one week.
type PlanListResult struct {
	// Project is the one project the view was narrowed to; empty = all.
	Project string `json:"project,omitempty"`
	*storage.PlanView
	Note string `json:"note,omitempty"`
}

// PlanList returns the plan of one week, for one project or for all of them.
func PlanList(store storage.TaskStore, in PlanListInput) (*PlanListResult, error) {
	return planListAt(store, in, time.Now())
}

func planListAt(store storage.TaskStore, in PlanListInput, now time.Time) (*PlanListResult, error) {
	opts := storage.PlanViewOptions{Now: now}
	res := &PlanListResult{}
	if strings.TrimSpace(in.Project) != "" {
		slug, err := store.ResolveProject(in.Project)
		if err != nil {
			return nil, err
		}
		opts.Projects = []string{slug}
		res.Project = slug
	}
	if w := strings.TrimSpace(in.Week); w != "" {
		when, err := storage.ParsePlanWhen(w, now)
		if err != nil {
			return nil, validation(fmt.Errorf("week %q: want next, a day YYYY-MM-DD or an ISO week YYYY-Www", in.Week))
		}
		from, _, ok := storage.PlanWhenRange(when, nil)
		if !ok {
			return nil, validation(fmt.Errorf("week %q: want next, a day YYYY-MM-DD or an ISO week YYYY-Www", in.Week))
		}
		opts.Week = from
	}
	v, err := storage.BuildPlanView(store, opts)
	if err != nil {
		return nil, err
	}
	res.PlanView = v
	if n := len(v.Overdue); n > 0 {
		res.Note = fmt.Sprintf("%d open item%s from earlier weeks - each one waits for a decision: move it (pm_plan_update when) or drop it (status dropped). Nothing moves by itself.", n, plural(n))
	}
	return res, nil
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// PlanAdd adds one item to a project's plan.
func PlanAdd(store storage.TaskStore, in PlanAddInput) (*PlanItemResult, error) {
	return planAddAt(store, in, time.Now())
}

func planAddAt(store storage.TaskStore, in PlanAddInput, now time.Time) (*PlanItemResult, error) {
	slug, err := store.ResolveProject(in.Project)
	if err != nil {
		return nil, err
	}
	when, err := storage.ParsePlanWhen(in.When, now)
	if err != nil {
		return nil, validation(err)
	}
	item := storage.PlanItem{Text: in.Text, When: when, Refs: in.Refs, Kind: strings.TrimSpace(in.Kind)}
	if q := strings.TrimSpace(in.Task); q != "" {
		t, err := store.FindTask(slug, q)
		if err != nil {
			return nil, err
		}
		item.Task = t.Meta.ID
	}
	var windows []storage.PlanWindow
	if p, err := store.GetProject(slug); err == nil && p.Plan != nil {
		windows = p.Plan.Windows
	}

	release, err := store.LockProject(slug)
	if err != nil {
		return nil, err
	}
	defer release()
	dir := store.ProjectDir(slug)
	pf, err := storage.ReadPlan(dir)
	if err != nil {
		return nil, err
	}
	added, err := pf.Add(item, now)
	if err != nil {
		return nil, validation(err)
	}
	out := *added
	if err := storage.WritePlan(dir, pf); err != nil {
		return nil, err
	}
	res := &PlanItemResult{Project: slug, Item: out, Window: storage.PlanWhenLabel(out.When, windows)}
	if strings.HasPrefix(out.When, "@") && storage.FindPlanWindow(windows, out.When) == nil {
		res.Note = fmt.Sprintf("the project defines no window named %q - the item stands under later until one is added (pm plan window set)", strings.TrimPrefix(out.When, "@"))
	}
	return res, nil
}

// PlanUpdate edits one item in place: its text, its window, its status, its
// task link, more refs.
func PlanUpdate(store storage.TaskStore, in PlanUpdateInput) (*PlanItemResult, error) {
	return planUpdateAt(store, in, time.Now())
}

func planUpdateAt(store storage.TaskStore, in PlanUpdateInput, now time.Time) (*PlanItemResult, error) {
	slug, err := store.ResolveProject(in.Project)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.ID) == "" {
		return nil, validation(fmt.Errorf("id is required - the plan item to change"))
	}
	var when string
	if in.When != nil {
		if when, err = storage.ParsePlanWhen(*in.When, now); err != nil {
			return nil, validation(err)
		}
	}
	var taskID *string
	if in.Task != nil {
		id := ""
		if q := strings.TrimSpace(*in.Task); q != "" {
			t, err := store.FindTask(slug, q)
			if err != nil {
				return nil, err
			}
			id = t.Meta.ID
		}
		taskID = &id
	}
	var windows []storage.PlanWindow
	if p, err := store.GetProject(slug); err == nil && p.Plan != nil {
		windows = p.Plan.Windows
	}

	release, err := store.LockProject(slug)
	if err != nil {
		return nil, err
	}
	defer release()
	dir := store.ProjectDir(slug)
	pf, err := storage.ReadPlan(dir)
	if err != nil {
		return nil, err
	}
	it := pf.Find(in.ID)
	if it == nil {
		return nil, fmt.Errorf("plan item %q in project %s: %w", in.ID, slug, storage.ErrPlanItemNotFound)
	}
	if in.Text != nil {
		it.Text = strings.TrimSpace(*in.Text)
	}
	if taskID != nil {
		it.Task = *taskID
	}
	if it.Text == "" && it.Task == "" {
		return nil, validation(fmt.Errorf("a plan item needs text or a task"))
	}
	if in.When != nil {
		if err := it.SetWhen(when, windows); err != nil {
			return nil, validation(err)
		}
	}
	if in.Status != nil {
		if err := it.SetStatus(strings.TrimSpace(*in.Status), now); err != nil {
			return nil, validation(err)
		}
	}
	for _, r := range in.Refs {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		seen := false
		for _, have := range it.Refs {
			if have == r {
				seen = true
				break
			}
		}
		if !seen {
			it.Refs = append(it.Refs, r)
		}
	}
	out := *it
	if err := storage.WritePlan(dir, pf); err != nil {
		return nil, err
	}
	res := &PlanItemResult{Project: slug, Item: out, Window: storage.PlanWhenLabel(out.When, windows)}
	if out.Moves >= 3 && out.Status == storage.PlanOpen {
		res.Note = fmt.Sprintf("moved on %d times - decide whether this is still a plan or should be dropped", out.Moves)
	}
	return res, nil
}

// PlanRemove deletes one item for good - for a line added by mistake. An item
// that was really planned and not done is DROPPED (status), so the week keeps
// its record.
func PlanRemove(store storage.TaskStore, project, id string) (*PlanItemResult, error) {
	slug, err := store.ResolveProject(project)
	if err != nil {
		return nil, err
	}
	release, err := store.LockProject(slug)
	if err != nil {
		return nil, err
	}
	defer release()
	dir := store.ProjectDir(slug)
	pf, err := storage.ReadPlan(dir)
	if err != nil {
		return nil, err
	}
	it := pf.Find(id)
	if it == nil {
		return nil, fmt.Errorf("plan item %q in project %s: %w", id, slug, storage.ErrPlanItemNotFound)
	}
	out := *it
	kept := pf.Items[:0]
	for _, e := range pf.Items {
		if e.ID != out.ID {
			kept = append(kept, e)
		}
	}
	pf.Items = kept
	if err := storage.WritePlan(dir, pf); err != nil {
		return nil, err
	}
	return &PlanItemResult{Project: slug, Item: out, Window: storage.PlanWhenLabel(out.When, nil), Note: "removed"}, nil
}

// PlanWindows lists a project's named windows.
func PlanWindows(store storage.TaskStore, project string) (string, []storage.PlanWindow, error) {
	slug, err := store.ResolveProject(project)
	if err != nil {
		return "", nil, err
	}
	p, err := store.GetProject(slug)
	if err != nil {
		return "", nil, err
	}
	if p.Plan == nil {
		return slug, nil, nil
	}
	return slug, p.Plan.Windows, nil
}

// PlanWindowSet adds a named window to a project, or replaces the one with
// the same name (so re-dating a sprint is the same command as adding it).
// Windows are kept in date order.
func PlanWindowSet(store storage.TaskStore, project string, w storage.PlanWindow) (string, error) {
	slug, err := store.ResolveProject(project)
	if err != nil {
		return "", err
	}
	w.Name = strings.TrimSpace(w.Name)
	if err := storage.ValidatePlanWindow(w); err != nil {
		return "", validation(err)
	}
	_, err = store.MutateProject(slug, func(p *storage.Project) error {
		if p.Plan == nil {
			p.Plan = &storage.PlanConfig{}
		}
		if have := storage.FindPlanWindow(p.Plan.Windows, w.Name); have != nil {
			*have = w
		} else {
			p.Plan.Windows = append(p.Plan.Windows, w)
		}
		ws := p.Plan.Windows
		for i := 1; i < len(ws); i++ {
			for j := i; j > 0 && ws[j].From < ws[j-1].From; j-- {
				ws[j], ws[j-1] = ws[j-1], ws[j]
			}
		}
		return nil
	})
	return slug, err
}

// PlanWindowRemove deletes a named window. Items that name it stay, and read
// as "later" from then on.
func PlanWindowRemove(store storage.TaskStore, project, name string) (string, error) {
	slug, err := store.ResolveProject(project)
	if err != nil {
		return "", err
	}
	found := false
	_, err = store.MutateProject(slug, func(p *storage.Project) error {
		if p.Plan == nil {
			return nil
		}
		kept := p.Plan.Windows[:0]
		for _, w := range p.Plan.Windows {
			if strings.EqualFold(w.Name, strings.TrimSpace(name)) {
				found = true
				continue
			}
			kept = append(kept, w)
		}
		p.Plan.Windows = kept
		if len(kept) == 0 {
			p.Plan = nil
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if !found {
		return "", fmt.Errorf("window %q in project %s: %w", name, slug, storage.ErrPlanItemNotFound)
	}
	return slug, nil
}

// PlanContext is the plan block of pm_context: today's open items in full,
// everything else as counts - the week's rows are one pm_plan_list away.
type PlanContext struct {
	Week   string             `json:"week"`
	Window string             `json:"window,omitempty"`
	Today  []PlanContextRow   `json:"today"`
	Counts storage.PlanCounts `json:"counts"`
	Note   string             `json:"note,omitempty"`
}

// PlanContextRow is one of today's items, cut to what a cold start needs.
type PlanContextRow struct {
	Project string   `json:"project"`
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Task    string   `json:"task,omitempty"`
	Refs    []string `json:"refs,omitempty"`
}

// ContextPlanLimit caps today's rows in pm_context.
const ContextPlanLimit = 15

// planContext builds the block for one project (slug) or for all (""). Nil
// when there is nothing planned anywhere in view - no key at all, the journal
// rule.
func planContext(store storage.TaskStore, slug string, now time.Time) *PlanContext {
	opts := storage.PlanViewOptions{Now: now}
	if slug != "" {
		opts.Projects = []string{slug}
	}
	v, err := storage.BuildPlanView(store, opts)
	if err != nil {
		return &PlanContext{Today: []PlanContextRow{}, Note: "plan unreadable: " + err.Error()}
	}
	c := v.Counts
	if c.Today+c.Week+c.Overdue+c.Later+c.Done == 0 {
		return nil
	}
	pc := &PlanContext{Week: storage.PlanWhenLabel(v.Week, nil), Today: []PlanContextRow{}, Counts: c}
	if slug != "" {
		if w, ok := v.Windows[slug]; ok {
			pc.Window = fmt.Sprintf("%s (%s to %s)", w.Name, w.From, w.To)
		}
	}
	for _, r := range v.Rows {
		if !r.OnDay(v.Today) || r.Status != storage.PlanOpen {
			continue
		}
		if len(pc.Today) == ContextPlanLimit {
			break
		}
		pc.Today = append(pc.Today, PlanContextRow{Project: r.Project, ID: r.ID, Title: r.Title, Task: r.Task, Refs: r.Refs})
	}
	var notes []string
	if c.Today > len(pc.Today) {
		notes = append(notes, fmt.Sprintf("%d of %d items for today shown", len(pc.Today), c.Today))
	}
	if c.Overdue > 0 {
		notes = append(notes, fmt.Sprintf("%d open item%s from earlier weeks wait for a decision (move or drop)", c.Overdue, plural(c.Overdue)))
	}
	notes = append(notes, "the week's rows: pm_plan_list. The plan of a day or a week goes into the plan (pm_plan_add), never into a task.")
	pc.Note = strings.Join(notes, "; ")
	return pc
}
