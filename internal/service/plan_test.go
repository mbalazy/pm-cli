package service

import (
	"errors"
	"testing"
	"time"

	"github.com/mbalazy/pm-cli/internal/storage"
)

// planClock is a Wednesday: 2026-12-09, week 2026-W50.
var planClock = time.Date(2026, 12, 9, 10, 0, 0, 0, time.Local)

func TestPlanAddUpdateList(t *testing.T) {
	store := newTestStore(t)
	slug := "test"

	a, err := planAddAt(store, PlanAddInput{Project: slug, Text: "review the merge request", When: "today", Refs: []string{"!12"}}, planClock)
	if err != nil {
		t.Fatal(err)
	}
	if a.Item.ID != "p1" || a.Item.When != "2026-12-09" || a.Window != "Wed 9.12" {
		t.Fatalf("add: %+v", a)
	}
	// No when = this week.
	b, err := planAddAt(store, PlanAddInput{Project: slug, Text: "write the report"}, planClock)
	if err != nil || b.Item.When != "2026-W50" {
		t.Fatalf("default window: %v %+v", err, b)
	}
	// An undefined window is accepted, with a note saying where it stands.
	c, err := planAddAt(store, PlanAddInput{Project: slug, Text: "screens", When: "@Sprint 28"}, planClock)
	if err != nil || c.Note == "" {
		t.Fatalf("undefined window: %v %+v", err, c)
	}

	var verr *ValidationError
	if _, err := planAddAt(store, PlanAddInput{Project: slug, When: "today"}, planClock); !errors.As(err, &verr) {
		t.Errorf("no text and no task: want a validation error, got %v", err)
	}
	if _, err := planAddAt(store, PlanAddInput{Project: slug, Text: "x", When: "whenever"}, planClock); !errors.As(err, &verr) {
		t.Errorf("bad window: want a validation error, got %v", err)
	}
	if _, err := planAddAt(store, PlanAddInput{Project: "nope", Text: "x"}, planClock); !errors.Is(err, storage.ErrProjectNotFound) {
		t.Errorf("unknown project: %v", err)
	}
	if _, err := planAddAt(store, PlanAddInput{Project: slug, Task: "no-such-task-anywhere"}, planClock); !errors.Is(err, storage.ErrTaskNotFound) {
		t.Errorf("unknown task: %v", err)
	}

	// Move it on three times: the note asks for a decision.
	var u *PlanItemResult
	for _, w := range []string{"next", "2026-W52", "later"} {
		if u, err = planUpdateAt(store, PlanUpdateInput{Project: slug, ID: "p2", When: strp(w)}, planClock); err != nil {
			t.Fatal(err)
		}
	}
	if u.Item.Moves != 3 || u.Note == "" {
		t.Errorf("three pushes: %+v", u)
	}
	u, err = planUpdateAt(store, PlanUpdateInput{Project: slug, ID: "1", Status: strp("done"), Text: strp("review !12"), Refs: []string{"!12", "ACME-253"}}, planClock)
	if err != nil {
		t.Fatal(err)
	}
	if u.Item.Status != storage.PlanDone || u.Item.Closed != "2026-12-09" || u.Item.Text != "review !12" || len(u.Item.Refs) != 2 {
		t.Errorf("update: %+v", u.Item)
	}
	if _, err := planUpdateAt(store, PlanUpdateInput{Project: slug, ID: "p99", Status: strp("done")}, planClock); !errors.Is(err, storage.ErrPlanItemNotFound) {
		t.Errorf("unknown item: %v", err)
	}
	if _, err := planUpdateAt(store, PlanUpdateInput{Project: slug, ID: "p1", Status: strp("finished")}, planClock); !errors.As(err, &verr) {
		t.Errorf("bad status: %v", err)
	}
	if _, err := planUpdateAt(store, PlanUpdateInput{Project: slug, ID: "p1", Text: strp("")}, planClock); !errors.As(err, &verr) {
		t.Errorf("emptying the text of an item with no task: %v", err)
	}

	l, err := planListAt(store, PlanListInput{Project: slug}, planClock)
	if err != nil {
		t.Fatal(err)
	}
	if l.Project != slug || l.Week != "2026-W50" || len(l.Rows) != 1 || len(l.Later) != 2 || l.Counts.Done != 1 {
		t.Errorf("list: rows=%d later=%d counts=%+v", len(l.Rows), len(l.Later), l.Counts)
	}
	// Every project at once reads the same items.
	all, err := planListAt(store, PlanListInput{}, planClock)
	if err != nil || len(all.Rows) != 1 || all.Project != "" {
		t.Errorf("all projects: %v %+v", err, all)
	}
	if _, err := planListAt(store, PlanListInput{Week: "later"}, planClock); !errors.As(err, &verr) {
		t.Errorf("a week that is no week: %v", err)
	}
	next, err := planListAt(store, PlanListInput{Week: "next"}, planClock)
	if err != nil || next.Week != "2026-W51" {
		t.Errorf("next week: %v %+v", err, next)
	}

	if _, err := PlanRemove(store, slug, "p3"); err != nil {
		t.Fatal(err)
	}
	if _, err := PlanRemove(store, slug, "p3"); !errors.Is(err, storage.ErrPlanItemNotFound) {
		t.Errorf("removing twice: %v", err)
	}
}

func TestPlanOverdueNote(t *testing.T) {
	store := newTestStore(t)
	slug := "test"
	if _, err := planAddAt(store, PlanAddInput{Project: slug, Text: "left over", When: "2026-W49"}, planClock); err != nil {
		t.Fatal(err)
	}
	l, err := planListAt(store, PlanListInput{}, planClock)
	if err != nil || len(l.Overdue) != 1 || l.Note == "" {
		t.Fatalf("overdue: %v %+v", err, l)
	}
	pc := planContext(store, slug, planClock)
	if pc == nil || pc.Counts.Overdue != 1 || len(pc.Today) != 0 || pc.Note == "" {
		t.Errorf("context: %+v", pc)
	}
}

func TestPlanWindows(t *testing.T) {
	store := newTestStore(t)
	slug := "test"
	if _, err := PlanWindowSet(store, slug, storage.PlanWindow{Name: "Sprint 28", From: "2026-12-14", To: "2026-12-25"}); err != nil {
		t.Fatal(err)
	}
	if _, err := PlanWindowSet(store, slug, storage.PlanWindow{Name: "Sprint 27", From: "2026-11-30", To: "2026-12-11"}); err != nil {
		t.Fatal(err)
	}
	// Same name = the window is re-dated, not duplicated.
	if _, err := PlanWindowSet(store, slug, storage.PlanWindow{Name: "sprint 28", From: "2026-12-14", To: "2026-12-24"}); err != nil {
		t.Fatal(err)
	}
	_, ws, err := PlanWindows(store, slug)
	if err != nil || len(ws) != 2 || ws[0].Name != "Sprint 27" || ws[1].To != "2026-12-24" {
		t.Fatalf("windows: %v %+v", err, ws)
	}
	var verr *ValidationError
	if _, err := PlanWindowSet(store, slug, storage.PlanWindow{Name: "x", From: "2026-12-14", To: "2026-12-01"}); !errors.As(err, &verr) {
		t.Errorf("a window ending before it starts: %v", err)
	}
	// The running sprint is named in the context block.
	if _, err := planAddAt(store, PlanAddInput{Project: slug, Text: "screens", When: "@Sprint 27"}, planClock); err != nil {
		t.Fatal(err)
	}
	pc := planContext(store, slug, planClock)
	if pc == nil || pc.Window == "" || pc.Counts.Week != 1 {
		t.Errorf("context window: %+v", pc)
	}
	if _, err := PlanWindowRemove(store, slug, "Sprint 27"); err != nil {
		t.Fatal(err)
	}
	if _, err := PlanWindowRemove(store, slug, "Sprint 27"); !errors.Is(err, storage.ErrPlanItemNotFound) {
		t.Errorf("removing a window twice: %v", err)
	}
	// The item survives its window and stands under later.
	l, _ := planListAt(store, PlanListInput{Project: slug}, planClock)
	if len(l.Later) != 1 {
		t.Errorf("an item whose window is gone reads as later: %+v", l)
	}
}

func TestPlanContextAbsentWhenEmpty(t *testing.T) {
	store := newTestStore(t)
	slug := "test"
	if pc := planContext(store, slug, planClock); pc != nil {
		t.Errorf("no plan = no block, got %+v", pc)
	}
}
