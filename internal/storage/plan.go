package storage

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// A project plan is the record of what the user INTENDS to do, placed in a
// window of time: a day, a week, a month, a named window of the project (a
// sprint), or simply "later". It is the forward-looking twin of the timeline
// (what happened TO the project, append-only) and it exists because the plan
// of a week had nowhere to live: it was written into a task, which then grew
// by a hundred kilobytes in five days, and it died with that week because the
// next one needed a new task.
//
// Three rules shape it:
//
//   - An item is NOT a task. Most of what a week holds is a ticket, a merge
//     request, a meeting, a line of text; requiring a pm task per item would
//     mint title-only tasks. An item MAY name a pm task (Task), and then it
//     closes itself when that task is done.
//   - The plan is CURRENT TRUTH, edited in place (the Spec rule, not the Log
//     rule): an item is reworded, moved and closed. What happened stays in the
//     timeline and the task Logs.
//   - Nothing moves by itself. An open item whose window has passed is
//     OVERDUE and stays in its own block until the user moves it or drops it;
//     Moves counts how often it was pushed on, which is the signal that an
//     item is a wish and not a plan.
//
// Storage: one YAML file per project, <projectDir>/.plan/plan.yaml, written
// atomically. Callers hold LockProject around read -> mutate -> write.

// Plan item statuses - a closed set.
const (
	PlanOpen    = "open"
	PlanDone    = "done"
	PlanDropped = "dropped"
)

// PlanStatuses lists the legal statuses.
var PlanStatuses = []string{PlanOpen, PlanDone, PlanDropped}

// Plan item kinds. A todo is something to do; a date is a fixed point in time
// (the end of a sprint, a demo, a day off) that is never "done" and never
// becomes overdue - it only stands in its day.
const (
	PlanTodo = "todo"
	PlanDate = "date"
)

// PlanKinds lists the legal kinds.
var PlanKinds = []string{PlanTodo, PlanDate}

// PlanLater is the When of an item with no window yet.
const PlanLater = "later"

// PlanItem is one line of a plan.
type PlanItem struct {
	// ID is "p<n>", minted from the file's counter; unique within a project.
	ID string `yaml:"id" json:"id"`
	// Text is the line itself. May be empty when Task is set - the task's
	// title is shown then.
	Text string `yaml:"text,omitempty" json:"text,omitempty"`
	// Kind is PlanTodo (also when empty) or PlanDate.
	Kind string `yaml:"kind,omitempty" json:"kind,omitempty"`
	// When is the window, normalized: "2026-12-07" (a day), "2026-W50" (an ISO
	// week), "2026-12" (a month), "@Sprint 27" (a window named in the
	// project's plan.windows) or "later".
	When string `yaml:"when" json:"when"`
	// Task is the id of a pm task of the same project this item stands for.
	// The item reads as done once that task is done or archived.
	Task string `yaml:"task,omitempty" json:"task,omitempty"`
	// Refs are free references - a ticket key, a merge request, a URL.
	Refs []string `yaml:"refs,omitempty" json:"refs,omitempty"`
	// Status is one of PlanStatuses.
	Status string `yaml:"status" json:"status"`
	// Moves counts how many times the item was moved to a LATER window.
	Moves int `yaml:"moves,omitempty" json:"moves,omitempty"`
	// Created and Closed are days (YYYY-MM-DD).
	Created string `yaml:"created,omitempty" json:"created,omitempty"`
	Closed  string `yaml:"closed,omitempty" json:"closed,omitempty"`
}

// PlanFile is the on-disk shape of a project's plan.
type PlanFile struct {
	NextID int        `yaml:"next_id"`
	Items  []PlanItem `yaml:"items,omitempty"`
}

// PlanWindow is a named stretch of days a project plans in - a sprint, "Week
// 4" of an engagement. From and To are days (YYYY-MM-DD), both inclusive.
type PlanWindow struct {
	Name string `yaml:"name" json:"name"`
	From string `yaml:"from" json:"from"`
	To   string `yaml:"to" json:"to"`
}

// PlanConfig is the `plan:` block of project.yaml. A project with no block
// plans in calendar weeks.
type PlanConfig struct {
	Windows []PlanWindow `yaml:"windows,omitempty" json:"windows,omitempty"`
}

// PlanDir is where a project's plan lives.
func PlanDir(projectDir string) string { return filepath.Join(projectDir, ".plan") }

// PlanPath is the plan file of a project.
func PlanPath(projectDir string) string { return filepath.Join(PlanDir(projectDir), "plan.yaml") }

// ReadPlan loads a project's plan. A missing file is an empty plan; a file
// that exists and does not parse is an error, never an empty plan a following
// write would then clobber.
func ReadPlan(projectDir string) (*PlanFile, error) {
	data, err := os.ReadFile(PlanPath(projectDir))
	if err != nil {
		if os.IsNotExist(err) {
			return &PlanFile{}, nil
		}
		return nil, fmt.Errorf("reading plan: %w", err)
	}
	var pf PlanFile
	if err := yaml.Unmarshal(data, &pf); err != nil {
		return nil, fmt.Errorf("parsing plan %s: %w", PlanPath(projectDir), err)
	}
	return &pf, nil
}

// WritePlan writes a project's plan atomically.
func WritePlan(projectDir string, pf *PlanFile) error {
	data, err := yaml.Marshal(pf)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(PlanDir(projectDir), 0755); err != nil {
		return err
	}
	return atomicWriteFile(PlanPath(projectDir), data, 0644)
}

// Find returns the item with the given id ("p7"; a bare "7" is accepted).
func (pf *PlanFile) Find(id string) *PlanItem {
	id = strings.TrimSpace(id)
	if _, err := strconv.Atoi(id); err == nil {
		id = "p" + id
	}
	for i := range pf.Items {
		if pf.Items[i].ID == id {
			return &pf.Items[i]
		}
	}
	return nil
}

// Add validates the item, mints its id, stamps Created and appends it.
func (pf *PlanFile) Add(it PlanItem, now time.Time) (*PlanItem, error) {
	it.Text = strings.TrimSpace(it.Text)
	it.Task = strings.TrimSpace(it.Task)
	if it.Text == "" && it.Task == "" {
		return nil, invalidValue("a plan item needs text or a task")
	}
	if it.Kind == "" {
		it.Kind = PlanTodo
	}
	if err := ValidatePlanKind(it.Kind); err != nil {
		return nil, err
	}
	if err := ValidatePlanWhen(it.When); err != nil {
		return nil, err
	}
	if it.Kind == PlanDate && !planDayRe.MatchString(it.When) {
		return nil, invalidValue("a date item stands on a day - give when as YYYY-MM-DD, not %q", it.When)
	}
	it.Refs = cleanRefs(it.Refs)
	it.Status = PlanOpen
	it.Moves = 0
	it.Closed = ""
	it.Created = now.Format(stampDateLayout)
	// The counter never goes backwards, also over a hand-edited file whose
	// next_id fell behind its items.
	next := pf.NextID
	for _, e := range pf.Items {
		if n, err := strconv.Atoi(strings.TrimPrefix(e.ID, "p")); err == nil && n >= next {
			next = n + 1
		}
	}
	if next < 1 {
		next = 1
	}
	it.ID = "p" + strconv.Itoa(next)
	pf.NextID = next + 1
	pf.Items = append(pf.Items, it)
	return &pf.Items[len(pf.Items)-1], nil
}

// SetWhen moves an item to another window. Moving an item to a window that
// starts later than its current one counts as a push (Moves); pulling it
// earlier, or naming a day inside the week it already had, does not.
func (it *PlanItem) SetWhen(when string, windows []PlanWindow) error {
	if err := ValidatePlanWhen(when); err != nil {
		return err
	}
	if it.Kind == PlanDate && !planDayRe.MatchString(when) {
		return invalidValue("a date item stands on a day - give when as YYYY-MM-DD, not %q", when)
	}
	if when == it.When {
		return nil
	}
	oldFrom, _, oldOK := PlanWhenRange(it.When, windows)
	newFrom, _, newOK := PlanWhenRange(when, windows)
	switch {
	case !newOK && oldOK: // a dated item pushed to "later"
		it.Moves++
	case newOK && oldOK && weekStart(newFrom).After(weekStart(oldFrom)):
		it.Moves++
	}
	it.When = when
	return nil
}

// SetStatus closes or reopens an item, stamping Closed.
func (it *PlanItem) SetStatus(status string, now time.Time) error {
	if err := ValidatePlanStatus(status); err != nil {
		return err
	}
	if it.Kind == PlanDate && status == PlanDone {
		return invalidValue("a date item is a point in time, not something to finish - drop it instead")
	}
	if status == it.Status {
		return nil
	}
	it.Status = status
	if status == PlanOpen {
		it.Closed = ""
	} else {
		it.Closed = now.Format(stampDateLayout)
	}
	return nil
}

// ValidatePlanStatus rejects anything outside PlanStatuses.
func ValidatePlanStatus(s string) error {
	for _, k := range PlanStatuses {
		if s == k {
			return nil
		}
	}
	return invalidValue("invalid plan status %q (want one of: %s)", s, strings.Join(PlanStatuses, ", "))
}

// ValidatePlanKind rejects anything outside PlanKinds.
func ValidatePlanKind(s string) error {
	for _, k := range PlanKinds {
		if s == k {
			return nil
		}
	}
	return invalidValue("invalid plan kind %q (want one of: %s)", s, strings.Join(PlanKinds, ", "))
}

var (
	planDayRe   = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	planSpanRe  = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})\.\.(\d{4}-\d{2}-\d{2})$`)
	planWeekRe  = regexp.MustCompile(`^(\d{4})-W(\d{2})$`)
	planMonthRe = regexp.MustCompile(`^\d{4}-\d{2}$`)
)

// ValidatePlanWhen checks a NORMALIZED when (see PlanItem.When). User input
// goes through ParsePlanWhen first.
func ValidatePlanWhen(when string) error {
	switch {
	case when == PlanLater:
		return nil
	case strings.HasPrefix(when, "@"):
		if strings.TrimSpace(when[1:]) == "" || strings.ContainsAny(when, "\n\r") {
			return invalidValue("a window reference needs a name: @<name>")
		}
		return nil
	case planDayRe.MatchString(when):
		if _, err := time.Parse(stampDateLayout, when); err != nil {
			return invalidValue("plan day %q is not a date", when)
		}
		return nil
	case planSpanRe.MatchString(when):
		m := planSpanRe.FindStringSubmatch(when)
		from, err1 := time.Parse(stampDateLayout, m[1])
		to, err2 := time.Parse(stampDateLayout, m[2])
		if err1 != nil || err2 != nil {
			return invalidValue("plan days %q: not two dates", when)
		}
		if !to.After(from) {
			return invalidValue("plan days %q: the last day must be after the first", when)
		}
		return nil
	case planWeekRe.MatchString(when):
		if _, ok := isoWeekMonday(when, time.Local); !ok {
			return invalidValue("plan week %q is not an ISO week", when)
		}
		return nil
	case planMonthRe.MatchString(when):
		if _, err := time.Parse("2006-01", when); err != nil {
			return invalidValue("plan month %q is not a month", when)
		}
		return nil
	}
	return invalidValue("invalid plan window %q (want a day YYYY-MM-DD, days YYYY-MM-DD..YYYY-MM-DD, a week YYYY-Www, a month YYYY-MM, @<window name> or later)", when)
}

// planWeekdays maps the weekday words ParsePlanWhen accepts (English and
// Polish, with and without diacritics) to an offset from Monday.
var planWeekdays = map[string]int{
	"mon": 0, "monday": 0, "pn": 0, "pon": 0,
	"tue": 1, "tuesday": 1, "wt": 1,
	"wed": 2, "wednesday": 2, "sr": 2, "śr": 2,
	"thu": 3, "thursday": 3, "czw": 3,
	"fri": 4, "friday": 4, "pt": 4,
	"sat": 5, "saturday": 5, "sob": 5,
	"sun": 6, "sunday": 6, "nd": 6, "ndz": 6,
}

// ParsePlanWhen turns what a person types into a normalized when. Besides the
// normalized forms it accepts: today / dzis, tomorrow / jutro, a weekday (mon,
// pt - the day of the CURRENT week), week / this-week / tydzien, next /
// next-week, month, next-month, later / pozniej, and several days in a row as
// <day>..<day> where each side is any of the day forms (mon..wed,
// today..fri, 2026-12-07..2026-12-09). An empty input is this week.
func ParsePlanWhen(input string, now time.Time) (string, error) {
	in := strings.TrimSpace(input)
	if a, b, ok := strings.Cut(in, ".."); ok {
		from, err := ParsePlanWhen(a, now)
		if err != nil {
			return "", err
		}
		to, err := ParsePlanWhen(b, now)
		if err != nil {
			return "", err
		}
		if !planDayRe.MatchString(from) || !planDayRe.MatchString(to) || strings.TrimSpace(a) == "" || strings.TrimSpace(b) == "" {
			return "", invalidValue("plan days %q: both sides of .. must be a day (a date, a weekday, today, tomorrow)", input)
		}
		if from == to {
			return from, nil
		}
		span := from + ".." + to
		return span, ValidatePlanWhen(span)
	}
	low := strings.ToLower(in)
	monday := weekStart(now)
	switch low {
	case "", "week", "this-week", "tydzien", "tydzień":
		return isoWeekString(monday), nil
	case "today", "dzis", "dziś":
		return now.Format(stampDateLayout), nil
	case "tomorrow", "jutro":
		return now.AddDate(0, 0, 1).Format(stampDateLayout), nil
	case "next", "next-week":
		return isoWeekString(monday.AddDate(0, 0, 7)), nil
	case "month", "this-month":
		return now.Format("2006-01"), nil
	case "next-month":
		return time.Date(now.Year(), now.Month()+1, 1, 0, 0, 0, 0, now.Location()).Format("2006-01"), nil
	case "later", "pozniej", "później":
		return PlanLater, nil
	}
	if off, ok := planWeekdays[low]; ok {
		return monday.AddDate(0, 0, off).Format(stampDateLayout), nil
	}
	if strings.HasPrefix(in, "@") {
		in = "@" + strings.TrimSpace(in[1:])
	}
	if planWeekRe.MatchString(strings.ToUpper(in)) {
		in = strings.ToUpper(in)
	}
	if err := ValidatePlanWhen(in); err != nil {
		return "", err
	}
	return in, nil
}

// weekStart is the Monday 00:00 of t's week, in t's zone.
func weekStart(t time.Time) time.Time {
	off := (int(t.Weekday()) + 6) % 7
	return time.Date(t.Year(), t.Month(), t.Day()-off, 0, 0, 0, 0, t.Location())
}

// PlanWeekStart is the Monday 00:00 of t's week.
func PlanWeekStart(t time.Time) time.Time { return weekStart(t) }

func isoWeekString(t time.Time) string {
	y, w := t.ISOWeek()
	return fmt.Sprintf("%04d-W%02d", y, w)
}

// PlanWeekString is the normalized when of t's ISO week ("2026-W50").
func PlanWeekString(t time.Time) string { return isoWeekString(t) }

// isoWeekMonday is the Monday of a normalized ISO week string.
func isoWeekMonday(week string, loc *time.Location) (time.Time, bool) {
	m := planWeekRe.FindStringSubmatch(week)
	if m == nil {
		return time.Time{}, false
	}
	y, _ := strconv.Atoi(m[1])
	w, _ := strconv.Atoi(m[2])
	if w < 1 || w > 53 {
		return time.Time{}, false
	}
	// January 4th is always in ISO week 1.
	mon := weekStart(time.Date(y, 1, 4, 0, 0, 0, 0, loc)).AddDate(0, 0, (w-1)*7)
	if gy, gw := mon.ISOWeek(); gy != y || gw != w {
		return time.Time{}, false
	}
	return mon, true
}

// FindPlanWindow looks a window up by name, case-insensitively.
func FindPlanWindow(windows []PlanWindow, name string) *PlanWindow {
	name = strings.TrimSpace(strings.TrimPrefix(name, "@"))
	for i := range windows {
		if strings.EqualFold(windows[i].Name, name) {
			return &windows[i]
		}
	}
	return nil
}

// ValidatePlanWindow checks a window's name and its two days.
func ValidatePlanWindow(w PlanWindow) error {
	if strings.TrimSpace(w.Name) == "" || strings.ContainsAny(w.Name, "@\n\r") {
		return invalidValue("a plan window needs a name (no @, one line)")
	}
	from, err := time.Parse(stampDateLayout, w.From)
	if err != nil {
		return invalidValue("window %q: from %q is not YYYY-MM-DD", w.Name, w.From)
	}
	to, err := time.Parse(stampDateLayout, w.To)
	if err != nil {
		return invalidValue("window %q: to %q is not YYYY-MM-DD", w.Name, w.To)
	}
	if to.Before(from) {
		return invalidValue("window %q ends (%s) before it starts (%s)", w.Name, w.To, w.From)
	}
	return nil
}

// CurrentPlanWindow is the project's window holding the given day, if any.
func CurrentPlanWindow(windows []PlanWindow, now time.Time) *PlanWindow {
	day := now.Format(stampDateLayout)
	for i := range windows {
		if windows[i].From <= day && day <= windows[i].To {
			return &windows[i]
		}
	}
	return nil
}

// PlanWhenRange resolves a when to its first and last day (both at 00:00,
// local zone). False for "later" and for a window the project does not define
// - those have no place on the calendar.
func PlanWhenRange(when string, windows []PlanWindow) (from, to time.Time, ok bool) {
	loc := time.Local
	switch {
	case planDayRe.MatchString(when):
		d, err := time.ParseInLocation(stampDateLayout, when, loc)
		return d, d, err == nil
	case planSpanRe.MatchString(when):
		m := planSpanRe.FindStringSubmatch(when)
		f, err1 := time.ParseInLocation(stampDateLayout, m[1], loc)
		t, err2 := time.ParseInLocation(stampDateLayout, m[2], loc)
		return f, t, err1 == nil && err2 == nil
	case planWeekRe.MatchString(when):
		mon, ok := isoWeekMonday(when, loc)
		return mon, mon.AddDate(0, 0, 6), ok
	case planMonthRe.MatchString(when):
		d, err := time.ParseInLocation("2006-01", when, loc)
		return d, d.AddDate(0, 1, -1), err == nil
	case strings.HasPrefix(when, "@"):
		w := FindPlanWindow(windows, when)
		if w == nil {
			return time.Time{}, time.Time{}, false
		}
		f, err1 := time.ParseInLocation(stampDateLayout, w.From, loc)
		t, err2 := time.ParseInLocation(stampDateLayout, w.To, loc)
		return f, t, err1 == nil && err2 == nil
	}
	return time.Time{}, time.Time{}, false
}

// Plan slots: where an item stands in the view of one week.
const (
	PlanSlotOverdue = "overdue" // open, its window ended before the current week
	PlanSlotDay     = "day"     // on a day of the viewed week
	PlanSlotWeek    = "week"    // in the viewed week (or a window running in it), no day
	PlanSlotLater   = "later"   // beyond the viewed week, or no window at all
)

// PlanRow is one item placed in a week's view.
type PlanRow struct {
	Project string `json:"project"`
	PlanItem
	// Title is what a surface prints: the item's text, or the linked task's
	// title when the item has none.
	Title string `json:"title"`
	// Slot is one of the PlanSlot constants; Day (YYYY-MM-DD) is set for
	// PlanSlotDay.
	Slot string `json:"slot"`
	Day  string `json:"day,omitempty"`
	// DayTo is set when the item takes several days in a row: the last of
	// them inside the viewed week (Day is the first one inside it).
	DayTo string `json:"day_to,omitempty"`
	// Label says which window a later / overdue / week item belongs to, in
	// words ("7-13.12", "December", "Sprint 27").
	Label string `json:"label,omitempty"`
	// TaskStatus is the linked task's status, when the item names a task that
	// exists.
	TaskStatus string `json:"task_status,omitempty"`
}

// PlanDays splits a when that is several days in a row ("a..b") into its two
// days; false for every other when.
func PlanDays(when string) (from, to time.Time, ok bool) {
	if !planSpanRe.MatchString(when) {
		return time.Time{}, time.Time{}, false
	}
	return PlanWhenRange(when, nil)
}

// PlanDaysString is the normalized when of the days from..to; one day when
// they are the same.
func PlanDaysString(from, to time.Time) string {
	if !to.After(from) {
		return from.Format(stampDateLayout)
	}
	return from.Format(stampDateLayout) + ".." + to.Format(stampDateLayout)
}

// OnDay reports whether the row stands on the given day (YYYY-MM-DD): its one
// day, or any day of the several it takes.
func (r PlanRow) OnDay(day string) bool {
	if r.Slot != PlanSlotDay || r.Day == "" {
		return false
	}
	if r.DayTo == "" {
		return r.Day == day
	}
	return r.Day <= day && day <= r.DayTo
}

// PlanCounts are the numbers pm_context carries instead of the rows.
type PlanCounts struct {
	Today   int `json:"today"`
	Week    int `json:"week"`
	Overdue int `json:"overdue"`
	Later   int `json:"later"`
	Done    int `json:"done"`
}

// PlanView is the plan of one week across the projects asked for.
type PlanView struct {
	// WeekStart is the Monday of the viewed week; Today is the real day.
	WeekStart string `json:"week_start"`
	WeekEnd   string `json:"week_end"`
	Week      string `json:"week"`
	Today     string `json:"today"`
	// Windows are the named windows running in the viewed week, per project.
	Windows map[string]PlanWindow `json:"windows,omitempty"`
	// Overdue: open items whose window ended before the CURRENT week - the
	// "from earlier weeks" block, waiting for a decision. Rows: everything
	// standing in the viewed week (open and closed). Later: open items beyond
	// it.
	Overdue []PlanRow  `json:"overdue"`
	Rows    []PlanRow  `json:"rows"`
	Later   []PlanRow  `json:"later"`
	Counts  PlanCounts `json:"counts"`
}

// PlanViewOptions narrows and dates a view.
type PlanViewOptions struct {
	// Projects to read; empty = every active project.
	Projects []string
	// Now is the real clock (injected in tests). Week is any day of the week
	// to view; zero = Now's week.
	Now  time.Time
	Week time.Time
}

// BuildPlanView reads the plans of the given projects and places every item
// in the viewed week. A linked task that is done or archived closes its item
// on READ - nothing is written, the task stays the one source of that fact.
func BuildPlanView(store TaskStore, opts PlanViewOptions) (*PlanView, error) {
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	week := opts.Week
	if week.IsZero() {
		week = now
	}
	projects := opts.Projects
	if len(projects) == 0 {
		var err error
		if projects, err = store.ListActiveProjects(); err != nil {
			return nil, err
		}
	}
	viewFrom := weekStart(week)
	viewTo := viewFrom.AddDate(0, 0, 6)
	curFrom := weekStart(now)
	today := now.Format(stampDateLayout)
	v := &PlanView{
		WeekStart: viewFrom.Format(stampDateLayout),
		WeekEnd:   viewTo.Format(stampDateLayout),
		Week:      isoWeekString(viewFrom),
		Today:     today,
		Windows:   map[string]PlanWindow{},
		Overdue:   []PlanRow{},
		Rows:      []PlanRow{},
		Later:     []PlanRow{},
	}
	for _, slug := range projects {
		pf, err := ReadPlan(store.ProjectDir(slug))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", slug, err)
		}
		var windows []PlanWindow
		if p, err := store.GetProject(slug); err == nil && p.Plan != nil {
			windows = p.Plan.Windows
		}
		for _, w := range windows {
			f, t, ok := PlanWhenRange("@"+w.Name, windows)
			if ok && !f.After(viewTo) && !t.Before(viewFrom) {
				v.Windows[slug] = w
				break
			}
		}
		if len(pf.Items) == 0 {
			continue
		}
		var tasks map[string]*Task
		for i := range pf.Items {
			if pf.Items[i].Task != "" {
				ts, _ := store.GetTasks(slug)
				tasks = make(map[string]*Task, len(ts))
				for _, t := range ts {
					tasks[t.Meta.ID] = t
				}
				break
			}
		}
		for _, it := range pf.Items {
			row := PlanRow{Project: slug, PlanItem: it, Title: it.Text}
			if t := tasks[it.Task]; t != nil {
				row.TaskStatus = string(t.Meta.Status)
				if row.Title == "" {
					row.Title = t.Meta.Title
				}
				if row.Status == PlanOpen && (t.Meta.Status == StatusDone || t.Meta.Status == StatusArchived) {
					row.Status = PlanDone
					row.Closed = StampDate(t.Meta.StatusChanged)
				}
			}
			if row.Title == "" {
				row.Title = it.Task
			}
			placePlanRow(&row, windows, viewFrom, viewTo, curFrom)
			switch row.Slot {
			case PlanSlotOverdue:
				v.Overdue = append(v.Overdue, row)
				v.Counts.Overdue++
			case PlanSlotLater:
				v.Later = append(v.Later, row)
				v.Counts.Later++
			case PlanSlotDay, PlanSlotWeek:
				v.Rows = append(v.Rows, row)
				switch {
				case row.Status == PlanDone:
					v.Counts.Done++
				case row.Status == PlanOpen:
					v.Counts.Week++
					if row.OnDay(today) {
						v.Counts.Today++
					}
				}
			}
		}
	}
	sortPlanRows(v.Overdue)
	sortPlanRows(v.Rows)
	sortPlanRows(v.Later)
	return v, nil
}

// placePlanRow decides the slot. An empty Slot afterwards means the row does
// not belong in this view (closed outside the viewed week, a date that
// passed).
func placePlanRow(row *PlanRow, windows []PlanWindow, viewFrom, viewTo, curFrom time.Time) {
	from, to, dated := PlanWhenRange(row.When, windows)
	row.Label = PlanWhenLabel(row.When, windows)
	inView := func(d time.Time) bool { return !d.Before(viewFrom) && !d.After(viewTo) }
	open := row.Status == PlanOpen
	// Several days in a row: the row stands on those of them inside the view.
	span := planSpanRe.MatchString(row.When) && dated && !from.After(viewTo) && !to.Before(viewFrom)
	placeSpan := func() {
		f, t := from, to
		if f.Before(viewFrom) {
			f = viewFrom
		}
		if t.After(viewTo) {
			t = viewTo
		}
		row.Slot, row.Day = PlanSlotDay, f.Format(stampDateLayout)
		if t.After(f) {
			row.DayTo = t.Format(stampDateLayout)
		}
	}

	if !open {
		// A closed item shows in the week it was planned for; one closed in
		// the viewed week although planned earlier shows on the day it was
		// closed, so the week's view also says what got cleared.
		closed, err := time.ParseInLocation(stampDateLayout, row.Closed, time.Local)
		switch {
		case span:
			placeSpan()
		case dated && from.Equal(to) && inView(from):
			row.Slot, row.Day = PlanSlotDay, row.When
		case err == nil && inView(closed):
			row.Slot, row.Day = PlanSlotDay, row.Closed
		case dated && planWeekRe.MatchString(row.When) && from.Equal(viewFrom):
			row.Slot = PlanSlotWeek
		}
		return
	}
	switch {
	case !dated:
		row.Slot = PlanSlotLater
	case to.Before(curFrom) && to.Before(viewFrom):
		if row.Kind == PlanDate {
			return // a past point in time is not a debt
		}
		row.Slot = PlanSlotOverdue
	case span:
		placeSpan()
	case from.Equal(to) && inView(from):
		row.Slot, row.Day = PlanSlotDay, row.When
	case from.After(viewTo):
		row.Slot = PlanSlotLater
	case to.Before(viewFrom):
		// Between the current week and a future viewed week: not this view's.
		return
	case planMonthRe.MatchString(row.When):
		// A month is the rough "beyond this week" window even while it runs.
		row.Slot = PlanSlotLater
	default:
		row.Slot = PlanSlotWeek
	}
}

// PlanWhenLabel words a when for people: "Mon 7.12", "7-13.12", "December",
// the window's name, "later".
func PlanWhenLabel(when string, windows []PlanWindow) string {
	switch {
	case when == PlanLater || when == "":
		return "later"
	case strings.HasPrefix(when, "@"):
		return strings.TrimPrefix(when, "@")
	}
	from, to, ok := PlanWhenRange(when, windows)
	if !ok {
		return when
	}
	switch {
	case planDayRe.MatchString(when):
		return from.Format("Mon 2.1")
	case planSpanRe.MatchString(when):
		return from.Format("Mon 2.1") + " - " + to.Format("Mon 2.1")
	case planMonthRe.MatchString(when):
		return from.Format("January 2006")
	}
	if from.Month() == to.Month() {
		return fmt.Sprintf("%d-%d.%d", from.Day(), to.Day(), int(to.Month()))
	}
	return fmt.Sprintf("%d.%d-%d.%d", from.Day(), int(from.Month()), to.Day(), int(to.Month()))
}

// sortPlanRows: by project, then by where the window starts (undated last),
// then by id number, so a view is stable between reads.
func sortPlanRows(rows []PlanRow) {
	num := func(id string) int {
		n, _ := strconv.Atoi(strings.TrimPrefix(id, "p"))
		return n
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.Project != b.Project {
			return a.Project < b.Project
		}
		ak, bk := planSortKey(a), planSortKey(b)
		if ak != bk {
			return ak < bk
		}
		return num(a.ID) < num(b.ID)
	})
}

func planSortKey(r PlanRow) string {
	// Days first, in order; then the week's undated items; then by where the
	// window starts; an item with no place on the calendar last.
	switch {
	case r.Day != "":
		return "0" + r.Day
	case r.Slot == PlanSlotWeek:
		return "1"
	}
	if from, _, ok := PlanWhenRange(r.When, nil); ok {
		return "2" + from.Format(stampDateLayout)
	}
	return "3"
}
