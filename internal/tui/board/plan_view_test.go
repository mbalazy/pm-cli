package board

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/mbalazy/pm-cli/internal/service"
	"github.com/mbalazy/pm-cli/internal/storage"
)

// planModel is a board with one project and a few plan items, the plan view
// open on it.
func planModel(t *testing.T) *Model {
	t.Helper()
	m := newBoardModel(t,
		&storage.Task{Meta: storage.TaskMeta{ID: "p-1", Title: "Alert screen", Status: storage.StatusDoing}},
	)
	add := func(in service.PlanAddInput) {
		t.Helper()
		in.Project = "p"
		if _, err := service.PlanAdd(m.store, in); err != nil {
			t.Fatal(err)
		}
	}
	add(service.PlanAddInput{Text: "left over", When: "2020-W10"}) // p1, from earlier weeks
	add(service.PlanAddInput{Text: "write the report", When: "week"})
	add(service.PlanAddInput{Task: "p-1", When: "today"})
	add(service.PlanAddInput{Text: "someday", When: "later"})
	m.width, m.height = 120, 30
	m.openPlanView()
	return m
}

func planPress(t *testing.T, m *Model, keys ...tea.KeyMsg) *Model {
	t.Helper()
	cur := *m
	for _, k := range keys {
		res, _ := cur.updatePlan(k)
		next, ok := res.(Model)
		if !ok {
			t.Fatalf("updatePlan returned %T", res)
		}
		cur = next
	}
	return &cur
}

func planItem(t *testing.T, m *Model, id string) storage.PlanItem {
	t.Helper()
	pf, err := storage.ReadPlan(m.store.ProjectDir("p"))
	if err != nil {
		t.Fatal(err)
	}
	it := pf.Find(id)
	if it == nil {
		t.Fatalf("no plan item %s", id)
	}
	return *it
}

func TestPlanViewOpensOnTodayAndRendersTheMatrix(t *testing.T) {
	m := planModel(t)
	if m.currentView != viewPlan || m.planProject != "p" || m.planPrevView != viewBoard {
		t.Fatalf("view = %v project = %q prev = %v", m.currentView, m.planProject, m.planPrevView)
	}
	// The cursor starts on today's open item.
	if r := m.planSelected(); r == nil || r.ID != "p3" {
		t.Fatalf("cursor on %+v, want today's item p3", r)
	}
	out := m.viewPlan()
	for _, want := range []string{"Plan · p · week", "From earlier weeks (1)", "left over", "Alert screen", "write the report", "someday", "▸", "esc back"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	// The height contract: exactly m.height lines, at any size.
	for _, h := range []int{30, 12, 6, 3} {
		m.height = h
		if got := strings.Count(m.viewPlan(), "\n") + 1; got != h {
			t.Errorf("height %d: view has %d lines", h, got)
		}
	}
}

func TestPlanViewKeepsTheCursorVisibleWhenShort(t *testing.T) {
	m := planModel(t)
	m.height = 8
	m = planPress(t, m, keyRunes('G'))
	r := m.planSelected()
	if r == nil {
		t.Fatal("no selection")
	}
	out := m.viewPlan()
	if !strings.Contains(out, "▸") {
		t.Errorf("the cursor line scrolled out of an 8-line view:\n%s", out)
	}
	// The column header is pinned once it has scrolled off.
	if !strings.Contains(out, "Mon") {
		t.Errorf("the column header must stay on screen:\n%s", out)
	}
}

func TestPlanViewMovesAnItemColumnByColumn(t *testing.T) {
	m := planModel(t)
	today := time.Now()
	// Today's item one column right, then back.
	m = planPress(t, m, keyRunes('l'))
	next := today.AddDate(0, 0, 1)
	want := next.Format("2006-01-02")
	if wd := today.Weekday(); wd == time.Friday || wd == time.Saturday || wd == time.Sunday {
		// From the last day column on screen the next column is the week.
		if wd == time.Friday {
			want = storage.PlanWeekString(today)
		}
	}
	if wd := today.Weekday(); wd != time.Saturday && wd != time.Sunday {
		if got := planItem(t, m, "p3").When; got != want {
			t.Errorf("l moved today's item to %q, want %q", got, want)
		}
	}
	if r := m.planSelected(); r == nil || r.ID != "p3" {
		t.Errorf("the cursor must follow the moved item, on %+v", r)
	}

	// The item from earlier weeks enters the matrix at the week column: the
	// decision "this week", counted as a push.
	m = planPress(t, m, keyRunes('g'))
	if r := m.planSelected(); r == nil || r.ID != "p1" {
		t.Fatalf("g must land on the first row (the overdue one), got %+v", r)
	}
	m = planPress(t, m, keyRunes('l'))
	it := planItem(t, m, "p1")
	if it.When != storage.PlanWeekString(today) || it.Moves != 1 {
		t.Errorf("overdue -> week: %+v", it)
	}
	if strings.Contains(m.viewPlan(), "From earlier weeks") {
		t.Error("the overdue block must be gone once its item is decided")
	}
}

func TestPlanViewCloseDropAndShortcuts(t *testing.T) {
	m := planModel(t)
	// d closes, d again reopens.
	m = planPress(t, m, keyRunes('d'))
	if got := planItem(t, m, "p3").Status; got != storage.PlanDone {
		t.Errorf("d: status %q", got)
	}
	m = planPress(t, m, keyRunes('d'))
	if got := planItem(t, m, "p3").Status; got != storage.PlanOpen {
		t.Errorf("d twice: status %q", got)
	}
	// n = next week, t = today.
	m = planPress(t, m, keyRunes('n'))
	if got := planItem(t, m, "p3").When; got != storage.PlanWeekString(time.Now().AddDate(0, 0, 7)) {
		t.Errorf("n: when %q", got)
	}
	m = planPress(t, m, keyRunes('t'))
	if got := planItem(t, m, "p3").When; got != storage.Today() {
		t.Errorf("t: when %q", got)
	}
	// x drops; a closed item does not move.
	m = planPress(t, m, keyRunes('x'))
	if got := planItem(t, m, "p3").Status; got != storage.PlanDropped {
		t.Errorf("x: status %q", got)
	}
	m = planPress(t, m, keyRunes('l'))
	if m.planErr == "" || planItem(t, m, "p3").When != storage.Today() {
		t.Errorf("a closed item must not move: err %q when %q", m.planErr, planItem(t, m, "p3").When)
	}
}

func TestPlanViewPrompts(t *testing.T) {
	m := planModel(t)
	typed := func(s string) []tea.KeyMsg {
		var ks []tea.KeyMsg
		for _, r := range s {
			ks = append(ks, keyRunes(r))
		}
		return ks
	}
	enter := tea.KeyMsg{Type: tea.KeyEnter}
	esc := tea.KeyMsg{Type: tea.KeyEsc}

	// a adds to the viewed week and puts the cursor on the new item.
	m = planPress(t, m, keyRunes('a'))
	if m.planPrompt != "add" {
		t.Fatalf("a must open the add prompt, got %q", m.planPrompt)
	}
	m = planPress(t, m, append(typed("call the client"), enter)...)
	it := planItem(t, m, "p5")
	if it.Text != "call the client" || it.When != storage.PlanWeekString(time.Now()) || m.planPrompt != "" {
		t.Errorf("added item: %+v prompt %q", it, m.planPrompt)
	}
	if r := m.planSelected(); r == nil || r.ID != "p5" {
		t.Errorf("the cursor must stand on the new item, on %+v", r)
	}

	// m moves to a typed window; a bad one is an error line, not a write.
	m = planPress(t, m, keyRunes('m'))
	m = planPress(t, m, append(typed("later"), enter)...)
	if got := planItem(t, m, "p5").When; got != storage.PlanLater {
		t.Errorf("m later: when %q", got)
	}
	m = planPress(t, m, keyRunes('m'))
	m = planPress(t, m, append(typed("whenever"), enter)...)
	if m.planErr == "" || planItem(t, m, "p5").When != storage.PlanLater {
		t.Errorf("a bad window: err %q when %q", m.planErr, planItem(t, m, "p5").When)
	}
	// esc closes a prompt without leaving the view; the keys typed into it
	// are text, not commands.
	m = planPress(t, m, keyRunes('a'))
	m = planPress(t, m, append(typed("dx"), esc)...)
	if m.planPrompt != "" || m.currentView != viewPlan || planItem(t, m, "p5").Status != storage.PlanOpen {
		t.Errorf("esc in a prompt: prompt %q view %v", m.planPrompt, m.currentView)
	}
}

func TestPlanViewScopeWeekAndExit(t *testing.T) {
	m := planModel(t)
	// tab: p -> all -> p.
	m = planPress(t, m, tea.KeyMsg{Type: tea.KeyTab})
	if m.planProject != "" || !strings.Contains(m.viewPlan(), "all projects") {
		t.Errorf("tab must widen to all projects, got %q", m.planProject)
	}
	m = planPress(t, m, tea.KeyMsg{Type: tea.KeyTab})
	if m.planProject != "p" {
		t.Errorf("tab again must narrow to p, got %q", m.planProject)
	}
	// ] next week: this week's items leave the matrix, the overdue one stays.
	m = planPress(t, m, keyRunes(']'))
	out := m.viewPlan()
	if m.planWeek != 1 || strings.Contains(out, "write the report") || !strings.Contains(out, "left over") {
		t.Errorf("next week:\n%s", out)
	}
	m = planPress(t, m, keyRunes('['), keyRunes('['), keyRunes('0'))
	if m.planWeek != 0 {
		t.Errorf("0 must return to the current week, at %d", m.planWeek)
	}
	// esc returns to where the view was opened from, with the ★ marks fresh.
	m = planPress(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.currentView != viewBoard || !m.focusSet["p-1"] {
		t.Errorf("esc: view %v marks %v", m.currentView, m.focusSet)
	}
}

func TestPlanViewOpensTheTaskAndComesBack(t *testing.T) {
	m := planModel(t)
	// Cursor on p3, the item linked to p-1.
	m = planPress(t, m, keyRunes('o'))
	if m.currentView != viewDetail || m.detailTask == nil || m.detailTask.Meta.ID != "p-1" || m.previousView != viewPlan {
		t.Fatalf("o: view %v task %+v prev %v", m.currentView, m.detailTask, m.previousView)
	}
	res, _ := m.updateDetail(tea.KeyMsg{Type: tea.KeyEsc})
	if back := res.(Model); back.currentView != viewPlan {
		t.Errorf("esc from the detail returned to %v, want the plan", back.currentView)
	}
	// An item that is not a task says so.
	m = planModel(t)
	m = planPress(t, m, keyRunes('j'), keyRunes('o'))
	if m.currentView != viewPlan || m.planErr == "" {
		t.Errorf("o on a plain item: view %v err %q", m.currentView, m.planErr)
	}
}

func TestPlanViewSeveralDays(t *testing.T) {
	m := planModel(t)
	today := time.Now()
	day := func(n int) string { return today.AddDate(0, 0, n).Format("2006-01-02") }
	// > makes today's item two days long, then three; < takes a day back.
	m = planPress(t, m, keyRunes('>'))
	if got := planItem(t, m, "p3").When; got != day(0)+".."+day(1) {
		t.Fatalf("> : when %q", got)
	}
	m = planPress(t, m, keyRunes('>'), keyRunes('<'), keyRunes('<'))
	if got := planItem(t, m, "p3").When; got != day(0) {
		t.Errorf("> < < : when %q, want one day again", got)
	}
	// h/l move a several-day item as a whole.
	m = planPress(t, m, keyRunes('>'), keyRunes('l'))
	if got := planItem(t, m, "p3").When; got != day(1)+".."+day(2) {
		t.Errorf("l on two days: when %q", got)
	}
	// An item with no day has no length.
	m = planModel(t)
	m = planPress(t, m, keyRunes('j'), keyRunes('>'))
	if m.planErr == "" || planItem(t, m, "p2").When != storage.PlanWeekString(today) {
		t.Errorf("> on a week item: err %q when %q", m.planErr, planItem(t, m, "p2").When)
	}
}
