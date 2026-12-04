package storage

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// planNow is a Wednesday: 2026-12-09, week 2026-W50 (Mon 7.12 - Sun 13.12).
var planNow = time.Date(2026, 12, 9, 10, 0, 0, 0, time.Local)

func TestParsePlanWhen(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", "2026-W50"},
		{"week", "2026-W50"},
		{"tydzień", "2026-W50"},
		{"today", "2026-12-09"},
		{"dzis", "2026-12-09"},
		{"jutro", "2026-12-10"},
		{"mon", "2026-12-07"},
		{"pt", "2026-12-11"},
		{"śr", "2026-12-09"},
		{"next", "2026-W51"},
		{"month", "2026-12"},
		{"next-month", "2027-01"},
		{"later", "later"},
		{"później", "later"},
		{"2026-12-24", "2026-12-24"},
		{"2026-w52", "2026-W52"},
		{"2027-01", "2027-01"},
		{"@ Sprint 27", "@Sprint 27"},
	}
	for _, c := range cases {
		t.Run(c.in, func(t *testing.T) {
			got, err := ParsePlanWhen(c.in, planNow)
			if err != nil {
				t.Fatalf("ParsePlanWhen(%q): %v", c.in, err)
			}
			if got != c.want {
				t.Errorf("ParsePlanWhen(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
	for _, bad := range []string{"someday", "2026-13-01", "2026-W60", "2026-02-30", "@", "12.12"} {
		if _, err := ParsePlanWhen(bad, planNow); err == nil {
			t.Errorf("ParsePlanWhen(%q): want an error", bad)
		}
	}
}

func TestIsoWeekMonday(t *testing.T) {
	cases := []struct{ week, monday string }{
		{"2026-W50", "2026-12-07"},
		{"2026-W01", "2025-12-29"},
		{"2026-W53", "2026-12-28"},
		{"2027-W01", "2027-01-04"},
	}
	for _, c := range cases {
		mon, ok := isoWeekMonday(c.week, time.Local)
		if !ok || mon.Format(stampDateLayout) != c.monday {
			t.Errorf("isoWeekMonday(%s) = %s %v, want %s", c.week, mon.Format(stampDateLayout), ok, c.monday)
		}
	}
	if _, ok := isoWeekMonday("2025-W53", time.Local); ok {
		t.Error("2025 has no week 53")
	}
}

func TestPlanFileAddAndMutate(t *testing.T) {
	pf := &PlanFile{}
	a, err := pf.Add(PlanItem{Text: " review the merge request ", When: "2026-W50", Refs: []string{" !12 ", ""}}, planNow)
	if err != nil {
		t.Fatal(err)
	}
	if a.ID != "p1" || a.Status != PlanOpen || a.Kind != PlanTodo || a.Created != "2026-12-09" || a.Text != "review the merge request" || len(a.Refs) != 1 {
		t.Fatalf("unexpected item: %+v", *a)
	}
	b, _ := pf.Add(PlanItem{Task: "a-1", When: "later"}, planNow)
	if b.ID != "p2" || pf.NextID != 3 {
		t.Fatalf("id minting: %+v next=%d", *b, pf.NextID)
	}
	if _, err := pf.Add(PlanItem{When: "later"}, planNow); err == nil {
		t.Error("an item with neither text nor task must be refused")
	}
	if _, err := pf.Add(PlanItem{Text: "demo", Kind: PlanDate, When: "2026-W50"}, planNow); err == nil {
		t.Error("a date item needs a day")
	}
	if _, err := pf.Add(PlanItem{Text: "x", When: "whenever"}, planNow); err == nil {
		t.Error("an unknown window must be refused")
	}
	// A hand-edited file whose counter fell behind never re-mints a live id.
	pf.NextID = 1
	c, _ := pf.Add(PlanItem{Text: "c", When: "later"}, planNow)
	if c.ID != "p3" {
		t.Errorf("counter went backwards: %s", c.ID)
	}

	it := pf.Find("1")
	if it == nil || it.ID != "p1" {
		t.Fatal("Find by bare number")
	}
	// A day inside the same week is not a push; the next week is; later is.
	it.SetWhen("2026-12-11", nil)
	if it.Moves != 0 {
		t.Errorf("naming a day in the same week counted as a move: %d", it.Moves)
	}
	it.SetWhen("2026-W51", nil)
	it.SetWhen("later", nil)
	if it.Moves != 2 {
		t.Errorf("Moves = %d, want 2", it.Moves)
	}
	it.SetWhen("2026-W50", nil) // pulled back in
	if it.Moves != 2 {
		t.Errorf("pulling an item earlier counted as a move: %d", it.Moves)
	}
	if err := it.SetStatus(PlanDone, planNow); err != nil || it.Closed != "2026-12-09" {
		t.Errorf("done: %v %+v", err, *it)
	}
	if err := it.SetStatus(PlanOpen, planNow); err != nil || it.Closed != "" {
		t.Errorf("reopen: %v %+v", err, *it)
	}
	if err := it.SetStatus("finished", planNow); err == nil {
		t.Error("an unknown status must be refused")
	}
}

func TestPlanReadWrite(t *testing.T) {
	dir := t.TempDir()
	pf, err := ReadPlan(dir)
	if err != nil || len(pf.Items) != 0 {
		t.Fatalf("a missing plan is an empty plan: %v %+v", err, pf)
	}
	pf.Add(PlanItem{Text: "one", When: "later"}, planNow)
	if err := WritePlan(dir, pf); err != nil {
		t.Fatal(err)
	}
	got, err := ReadPlan(dir)
	if err != nil || len(got.Items) != 1 || got.Items[0].Text != "one" || got.NextID != 2 {
		t.Fatalf("round trip: %v %+v", err, got)
	}
	os.WriteFile(PlanPath(dir), []byte("items: [unclosed"), 0644)
	if _, err := ReadPlan(dir); err == nil {
		t.Error("an unparsable plan must be an error, not an empty plan")
	}
}

func planStore(t *testing.T, windows []PlanWindow, items ...PlanItem) *Store {
	t.Helper()
	store, dir := setupTestStore(t)
	if windows != nil {
		if _, err := store.MutateProject("alpha", func(p *Project) error {
			p.Plan = &PlanConfig{Windows: windows}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := WritePlan(filepath.Join(dir, "alpha"), &PlanFile{NextID: len(items) + 1, Items: items}); err != nil {
		t.Fatal(err)
	}
	return store
}

func TestBuildPlanViewSlots(t *testing.T) {
	windows := []PlanWindow{
		{Name: "Sprint 26", From: "2026-11-16", To: "2026-11-27"},
		{Name: "Sprint 27", From: "2026-11-30", To: "2026-12-11"},
		{Name: "Sprint 28", From: "2026-12-14", To: "2026-12-25"},
	}
	open := func(id, when string) PlanItem {
		return PlanItem{ID: id, Text: id, When: when, Status: PlanOpen, Kind: PlanTodo}
	}
	store := planStore(t, windows,
		open("p1", "2026-12-09"),  // today
		open("p2", "2026-12-11"),  // Friday
		open("p3", "2026-W50"),    // this week, no day
		open("p4", "2026-W49"),    // last week -> overdue
		open("p5", "2026-12-01"),  // a past day -> overdue
		open("p6", "2026-W51"),    // next week -> later
		open("p7", "2026-12"),     // this month -> later (rough)
		open("p8", "2026-11"),     // a past month -> overdue
		open("p9", "later"),       // no window
		open("p10", "@Sprint 27"), // the running sprint -> week
		open("p11", "@Sprint 26"), // an ended sprint -> overdue
		open("p12", "@Sprint 28"), // a future sprint -> later
		open("p13", "@Sprint 99"), // undefined -> later
		PlanItem{ID: "p14", Text: "sprint ends", Kind: PlanDate, When: "2026-12-11", Status: PlanOpen},
		PlanItem{ID: "p15", Text: "old demo", Kind: PlanDate, When: "2026-12-01", Status: PlanOpen}, // a past date -> gone
		PlanItem{ID: "p16", Text: "done monday", When: "2026-12-07", Status: PlanDone, Closed: "2026-12-07"},
		PlanItem{ID: "p17", Text: "old, cleared tuesday", When: "2026-W48", Status: PlanDone, Closed: "2026-12-08"},
		PlanItem{ID: "p18", Text: "done long ago", When: "2026-W40", Status: PlanDone, Closed: "2026-10-01"},
		PlanItem{ID: "p19", Text: "dropped last week", When: "2026-W49", Status: PlanDropped, Closed: "2026-12-04"},
	)
	v, err := BuildPlanView(store, PlanViewOptions{Projects: []string{"alpha"}, Now: planNow})
	if err != nil {
		t.Fatal(err)
	}
	if v.WeekStart != "2026-12-07" || v.WeekEnd != "2026-12-13" || v.Week != "2026-W50" || v.Today != "2026-12-09" {
		t.Fatalf("week header: %+v", v)
	}
	if w, ok := v.Windows["alpha"]; !ok || w.Name != "Sprint 27" {
		t.Errorf("running window: %+v", v.Windows)
	}
	slot := map[string]string{}
	day := map[string]string{}
	for _, group := range [][]PlanRow{v.Overdue, v.Rows, v.Later} {
		for _, r := range group {
			slot[r.ID], day[r.ID] = r.Slot, r.Day
		}
	}
	want := map[string]string{
		"p1": PlanSlotDay, "p2": PlanSlotDay, "p3": PlanSlotWeek,
		"p4": PlanSlotOverdue, "p5": PlanSlotOverdue, "p6": PlanSlotLater,
		"p7": PlanSlotLater, "p8": PlanSlotOverdue, "p9": PlanSlotLater,
		"p10": PlanSlotWeek, "p11": PlanSlotOverdue, "p12": PlanSlotLater,
		"p13": PlanSlotLater, "p14": PlanSlotDay, "p16": PlanSlotDay, "p17": PlanSlotDay,
	}
	for id, w := range want {
		if slot[id] != w {
			t.Errorf("%s: slot %q, want %q", id, slot[id], w)
		}
	}
	for _, gone := range []string{"p15", "p18", "p19"} {
		if s, ok := slot[gone]; ok {
			t.Errorf("%s must not be in the view, got slot %q", gone, s)
		}
	}
	if day["p17"] != "2026-12-08" {
		t.Errorf("an old item cleared this week shows on the day it was closed, got %q", day["p17"])
	}
	if len(v.Overdue) != 4 {
		t.Errorf("overdue rows: %d, want 4", len(v.Overdue))
	}
	// p1, p2, p3, p10, p14 are open in the week; p1 is today's.
	if v.Counts.Today != 1 || v.Counts.Week != 5 || v.Counts.Overdue != 4 || v.Counts.Later != 5 || v.Counts.Done != 2 {
		t.Errorf("counts: %+v", v.Counts)
	}

	// Next week's view: this week's open items are neither overdue nor shown.
	next, err := BuildPlanView(store, PlanViewOptions{Projects: []string{"alpha"}, Now: planNow, Week: planNow.AddDate(0, 0, 7)})
	if err != nil {
		t.Fatal(err)
	}
	nslot := map[string]string{}
	for _, group := range [][]PlanRow{next.Overdue, next.Rows, next.Later} {
		for _, r := range group {
			nslot[r.ID] = r.Slot
		}
	}
	if nslot["p6"] != PlanSlotWeek || nslot["p12"] != PlanSlotWeek || nslot["p4"] != PlanSlotOverdue {
		t.Errorf("next week: %+v", nslot)
	}
	if _, ok := nslot["p1"]; ok {
		t.Error("this week's item must not appear in next week's view")
	}
	if next.Windows["alpha"].Name != "Sprint 28" {
		t.Errorf("next week's window: %+v", next.Windows)
	}
}

func TestBuildPlanViewTaskLink(t *testing.T) {
	// setupTestStore: a-1 todo, a-2 doing, a-3 done.
	store := planStore(t, nil,
		PlanItem{ID: "p1", Task: "a-3", When: "2026-W50", Status: PlanOpen},
		PlanItem{ID: "p2", Task: "a-2", When: "2026-12-09", Status: PlanOpen},
		PlanItem{ID: "p3", Task: "a-404", Text: "kept text", When: "2026-12-09", Status: PlanOpen},
	)
	v, err := BuildPlanView(store, PlanViewOptions{Now: planNow})
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]PlanRow{}
	for _, r := range v.Rows {
		rows[r.ID] = r
	}
	if r := rows["p1"]; r.Status != PlanDone || r.Title != "Third task" || r.TaskStatus != "done" {
		t.Errorf("a done task closes its item on read: %+v", r)
	}
	if r := rows["p2"]; r.Status != PlanOpen || r.Title != "Second task" || r.TaskStatus != "doing" {
		t.Errorf("a live task: %+v", r)
	}
	if r := rows["p3"]; r.Status != PlanOpen || r.Title != "kept text" || r.TaskStatus != "" {
		t.Errorf("a missing task leaves the item as written: %+v", r)
	}
	// Nothing was written: the file still says open.
	pf, _ := ReadPlan(store.ProjectDir("alpha"))
	if pf.Find("p1").Status != PlanOpen {
		t.Error("the read must not write the derived status")
	}
}

func TestPlanWhenLabel(t *testing.T) {
	cases := []struct{ when, want string }{
		{"2026-12-09", "Wed 9.12"},
		{"2026-W50", "7-13.12"},
		{"2026-W49", "30.11-6.12"},
		{"2026-12", "December 2026"},
		{"@Sprint 27", "Sprint 27"},
		{"later", "later"},
	}
	for _, c := range cases {
		if got := PlanWhenLabel(c.when, nil); got != c.want {
			t.Errorf("PlanWhenLabel(%s) = %q, want %q", c.when, got, c.want)
		}
	}
}

func TestValidatePlanWindow(t *testing.T) {
	if err := ValidatePlanWindow(PlanWindow{Name: "Sprint 27", From: "2026-11-30", To: "2026-12-11"}); err != nil {
		t.Error(err)
	}
	for _, w := range []PlanWindow{
		{Name: "", From: "2026-11-30", To: "2026-12-11"},
		{Name: "@x", From: "2026-11-30", To: "2026-12-11"},
		{Name: "x", From: "30.11", To: "2026-12-11"},
		{Name: "x", From: "2026-12-11", To: "2026-11-30"},
	} {
		if err := ValidatePlanWindow(w); err == nil {
			t.Errorf("want an error for %+v", w)
		}
	}
}

// Several days in a row: "a..b" is one window, drawn on each of its days.
func TestPlanDaysInARow(t *testing.T) {
	// planNow is Wed 2026-12-09, week 7-13.12.
	for in, want := range map[string]string{
		"mon..wed":               "2026-12-07..2026-12-09",
		"today..fri":             "2026-12-09..2026-12-11",
		"2026-12-10..2026-12-15": "2026-12-10..2026-12-15",
		"pn .. sr":               "2026-12-07..2026-12-09",
		"wed..wed":               "2026-12-09", // one day is a day
	} {
		got, err := ParsePlanWhen(in, planNow)
		if err != nil || got != want {
			t.Errorf("ParsePlanWhen(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"fri..mon", "week..fri", "mon..later", "..fri", "mon..", "2026-12-09..2026-12-08"} {
		if got, err := ParsePlanWhen(bad, planNow); err == nil {
			t.Errorf("ParsePlanWhen(%q) = %q, want an error", bad, got)
		}
	}
	if err := ValidatePlanWhen("2026-12-09..2026-12-09"); err == nil {
		t.Error("a stored span of one day must be refused")
	}

	open := func(id, when string) PlanItem {
		return PlanItem{ID: id, Text: id, When: when, Status: PlanOpen, Kind: PlanTodo}
	}
	store := planStore(t, nil,
		open("p1", "2026-12-08..2026-12-10"), // inside the week, over today
		open("p2", "2026-12-11..2026-12-15"), // runs into next week
		open("p3", "2026-12-01..2026-12-04"), // ended last week
		open("p4", "2026-12-15..2026-12-16"), // next week only
		PlanItem{ID: "p5", Task: "a-2", When: "2026-12-07..2026-12-09", Status: PlanOpen},
	)
	v, err := BuildPlanView(store, PlanViewOptions{Now: planNow})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]PlanRow{}
	for _, r := range append(append(append([]PlanRow{}, v.Rows...), v.Overdue...), v.Later...) {
		got[r.ID] = r
	}
	if r := got["p1"]; r.Slot != PlanSlotDay || r.Day != "2026-12-08" || r.DayTo != "2026-12-10" || r.Label != "Tue 8.12 - Thu 10.12" {
		t.Errorf("p1 = %+v", r)
	}
	if r := got["p1"]; !r.OnDay("2026-12-09") || r.OnDay("2026-12-11") || r.OnDay("2026-12-07") {
		t.Errorf("p1 OnDay is wrong: %+v", r)
	}
	// Clipped to the viewed week.
	if r := got["p2"]; r.Slot != PlanSlotDay || r.Day != "2026-12-11" || r.DayTo != "2026-12-13" {
		t.Errorf("p2 = %+v", r)
	}
	if r := got["p3"]; r.Slot != PlanSlotOverdue {
		t.Errorf("p3 = %+v", r)
	}
	if r := got["p4"]; r.Slot != PlanSlotLater {
		t.Errorf("p4 = %+v", r)
	}
	// p1 and p5 stand on today.
	if v.Counts.Today != 2 {
		t.Errorf("today = %d, want 2", v.Counts.Today)
	}
	// Next week p2 shows its remaining days.
	next, _ := BuildPlanView(store, PlanViewOptions{Now: planNow, Week: planNow.AddDate(0, 0, 7)})
	for _, r := range next.Rows {
		if r.ID == "p2" && (r.Day != "2026-12-14" || r.DayTo != "2026-12-15") {
			t.Errorf("p2 next week = %+v", r)
		}
	}

	// Today's focus sees a task whose days cover today, and t takes it off.
	fp, _ := PlanFocus(store, planNow)
	if !fp.Contains("a-2") {
		t.Errorf("focus = %+v, want a-2 (its days cover today)", fp)
	}
	if on, err := TogglePlanToday(store, "alpha", "a-2", planNow); err != nil || on {
		t.Errorf("toggle off = %v, %v", on, err)
	}

	// Moving: a later start is a push, the same week is not.
	it := open("p9", "2026-12-08..2026-12-10")
	if err := it.SetWhen("2026-12-09..2026-12-11", nil); err != nil || it.Moves != 0 {
		t.Errorf("shift inside the week: %+v %v", it, err)
	}
	if err := it.SetWhen("2026-12-15..2026-12-17", nil); err != nil || it.Moves != 1 {
		t.Errorf("shift to next week: %+v %v", it, err)
	}
	date := PlanItem{ID: "p8", Kind: PlanDate, When: "2026-12-09", Status: PlanOpen}
	if err := date.SetWhen("2026-12-09..2026-12-10", nil); err == nil {
		t.Error("a date item stands on one day")
	}
}
