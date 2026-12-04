package storage

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFocusPlan_Contains(t *testing.T) {
	fp := FocusPlan{Tasks: []string{"a-1", "b-2"}}
	if !fp.Contains("a-1") {
		t.Error("should contain a-1")
	}
	if fp.Contains("c-3") {
		t.Error("should not contain c-3")
	}
}

// Today's focus is derived from the plan: the tasks linked from the OPEN items
// standing on today, nothing else.
func TestPlanFocus(t *testing.T) {
	// setupTestStore: a-1 todo, a-2 doing, a-3 done.
	store := planStore(t, nil,
		PlanItem{ID: "p1", Task: "a-2", When: "2026-12-09", Status: PlanOpen},
		PlanItem{ID: "p2", Task: "a-1", When: "2026-12-09", Status: PlanOpen},
		PlanItem{ID: "p3", Text: "a meeting, no task", When: "2026-12-09", Status: PlanOpen},
		PlanItem{ID: "p4", Task: "a-3", When: "2026-12-09", Status: PlanOpen},                         // its task is done
		PlanItem{ID: "p5", Task: "a-1", When: "2026-12-09", Status: PlanOpen, Text: "second mention"}, // same task twice
		PlanItem{ID: "p6", Task: "a-2", When: "2026-12-10", Status: PlanOpen},                         // tomorrow
	)
	fp, err := PlanFocus(store, planNow)
	if err != nil {
		t.Fatal(err)
	}
	if fp.Date != "2026-12-09" || len(fp.Tasks) != 2 || fp.Tasks[0] != "a-2" || fp.Tasks[1] != "a-1" {
		t.Fatalf("focus = %+v", fp)
	}

	// Nothing on today = no date at all.
	empty, err := PlanFocus(store, planNow.AddDate(0, 0, 20))
	if err != nil || empty.Date != "" || len(empty.Tasks) != 0 {
		t.Fatalf("empty focus = %+v (%v)", empty, err)
	}

	// An old focus.yaml is no longer read.
	os.WriteFile(filepath.Join(store.Root, "focus.yaml"), []byte("date: 2026-12-09\ntasks: [a-9]\n"), 0644)
	if fp, _ := PlanFocus(store, planNow); fp.Contains("a-9") {
		t.Errorf("focus.yaml must not be read: %+v", fp)
	}
}

func TestTogglePlanToday(t *testing.T) {
	store := planStore(t, nil)
	dir := store.ProjectDir("alpha")

	// On: a bare task-linked item for today.
	on, err := TogglePlanToday(store, "alpha", "a-1", planNow)
	if err != nil || !on {
		t.Fatalf("on: %v %v", on, err)
	}
	pf, _ := ReadPlan(dir)
	if len(pf.Items) != 1 || pf.Items[0].Task != "a-1" || pf.Items[0].When != "2026-12-09" || pf.Items[0].Text != "" {
		t.Fatalf("after on: %+v", pf.Items)
	}
	// Off the same day: the bare link leaves no trace.
	on, err = TogglePlanToday(store, "alpha", "a-1", planNow)
	if err != nil || on {
		t.Fatalf("off: %v %v", on, err)
	}
	if pf, _ = ReadPlan(dir); len(pf.Items) != 0 {
		t.Fatalf("a bare toggle must leave nothing behind: %+v", pf.Items)
	}

	// An item the user planned keeps existing: on moves it to today (a pull
	// earlier is no push), off returns it to the week.
	pf.Add(PlanItem{Text: "the big one", Task: "a-2", When: "2026-W51"}, planNow)
	pf.Add(PlanItem{Text: "closed already", Task: "a-2", When: "2026-12-09"}, planNow)
	pf.Items[1].Status = PlanDone
	WritePlan(dir, pf)
	if on, err = TogglePlanToday(store, "alpha", "a-2", planNow); err != nil || !on {
		t.Fatalf("on (existing): %v %v", on, err)
	}
	pf, _ = ReadPlan(dir)
	if len(pf.Items) != 2 || pf.Items[0].When != "2026-12-09" || pf.Items[0].Moves != 0 {
		t.Fatalf("the existing open item is moved, not doubled: %+v", pf.Items)
	}
	if on, err = TogglePlanToday(store, "alpha", "a-2", planNow); err != nil || on {
		t.Fatalf("off (existing): %v %v", on, err)
	}
	pf, _ = ReadPlan(dir)
	if len(pf.Items) != 2 || pf.Items[0].When != "2026-W50" || pf.Items[1].Status != PlanDone {
		t.Fatalf("an item with its own text goes back to the week: %+v", pf.Items)
	}
}
