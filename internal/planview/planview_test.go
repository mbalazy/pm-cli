package planview

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/mbalazy/pm-cli/internal/storage"
)

func row(project, id, title, slot, day, status string) storage.PlanRow {
	return storage.PlanRow{
		Project:  project,
		PlanItem: storage.PlanItem{ID: id, Text: title, Status: status, Kind: storage.PlanTodo},
		Title:    title, Slot: slot, Day: day,
	}
}

// view: week 2026-W50 (Mon 7.12 - Sun 13.12), today Wed 9.12.
func view() *storage.PlanView {
	date := row("acme", "p4", "sprint ends", storage.PlanSlotDay, "2026-12-11", storage.PlanOpen)
	date.Kind = storage.PlanDate
	later := row("orbit", "p1", "invoice", storage.PlanSlotLater, "", storage.PlanOpen)
	later.Label = "January 2027"
	old := row("acme", "p9", "left over", storage.PlanSlotOverdue, "", storage.PlanOpen)
	old.Label, old.Moves = "30.11-6.12", 2
	return &storage.PlanView{
		WeekStart: "2026-12-07", WeekEnd: "2026-12-13", Week: "2026-W50", Today: "2026-12-09",
		Windows: map[string]storage.PlanWindow{"acme": {Name: "Sprint 27", From: "2026-11-30", To: "2026-12-11"}},
		Overdue: []storage.PlanRow{old},
		Rows: []storage.PlanRow{
			row("acme", "p1", "review the merge request", storage.PlanSlotDay, "2026-12-09", storage.PlanOpen),
			row("acme", "p2", "done on monday", storage.PlanSlotDay, "2026-12-07", storage.PlanDone),
			row("acme", "p3", "write the report", storage.PlanSlotWeek, "", storage.PlanOpen),
			date,
		},
		Later:  []storage.PlanRow{later},
		Counts: storage.PlanCounts{Today: 1, Week: 3, Overdue: 1, Later: 1, Done: 1},
	}
}

func lineOf(t *testing.T, lines []Line, id string) string {
	t.Helper()
	for _, l := range lines {
		if l.Row != nil && l.Row.ID == id {
			return l.Text
		}
	}
	t.Fatalf("no line for %s", id)
	return ""
}

// col is the cell index of the first occurrence of mark in the line.
func col(line, mark string) int {
	i := strings.Index(line, mark)
	if i < 0 {
		return -1
	}
	return utf8.RuneCountInString(line[:i])
}

func TestRenderMatrix(t *testing.T) {
	lines := Render(view(), Options{Width: 110})
	text := Text(lines)

	for _, want := range []string{
		"Plan · all projects · week 7-13.12 (2026-W50)",
		"today: Wed 9.12",
		"From earlier weeks (1) - move or drop each:",
		"was 30.11-6.12 · moved 2x",
		"[Wed]",
		"acme · Sprint 27 (30.11-11.12)",
		"orbit",
		"January 2027",
		"open this week 3 · today 1 · done 1 · later 1 · from earlier weeks 1",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if strings.Contains(text, "Sat") {
		t.Errorf("weekend columns appear only when something stands on them:\n%s", text)
	}

	// The mark of each row stands under its own column header.
	var header string
	for _, l := range lines {
		if strings.Contains(l.Text, "[Wed]") {
			header = l.Text
		}
	}
	center := func(name string) int { return col(header, name) + utf8.RuneCountInString(name)/2 }
	near := func(got, want int) bool { return got >= want-1 && got <= want+1 }
	if got := col(lineOf(t, lines, "p1"), "●"); !near(got, center("[Wed]")) {
		t.Errorf("today's item at column %d, header at %d\n%s", got, center("[Wed]"), text)
	}
	if got := col(lineOf(t, lines, "p2"), "✓"); !near(got, center("Mon")) {
		t.Errorf("monday's done item at column %d, header at %d\n%s", got, center("Mon"), text)
	}
	if got := col(lineOf(t, lines, "p3"), "●"); !near(got, center("week")) {
		t.Errorf("the week item at column %d, header at %d\n%s", got, center("week"), text)
	}
	if got := col(lineOf(t, lines, "p4"), "◆"); !near(got, center("Fri")) {
		t.Errorf("the date at column %d, header at %d\n%s", got, center("Fri"), text)
	}
	if got := col(lineOf(t, lines, "p1"), "●"); got >= col(header, "later") {
		t.Errorf("a day item must not reach the later column")
	}

	// Every line fits the width.
	for _, l := range lines {
		if n := utf8.RuneCountInString(l.Text); n > 110 {
			t.Errorf("line is %d cells wide: %q", n, l.Text)
		}
	}
}

func TestRenderWeekendAndNarrow(t *testing.T) {
	v := view()
	v.Rows = append(v.Rows, row("acme", "p7", "saturday deploy", storage.PlanSlotDay, "2026-12-12", storage.PlanOpen))
	text := Text(Render(v, Options{Width: 80, Scope: "acme"}))
	if !strings.Contains(text, "Sat") || !strings.Contains(text, "Sun") {
		t.Errorf("an item on Saturday brings the weekend columns:\n%s", text)
	}
	if !strings.Contains(text, "Plan · acme ·") {
		t.Errorf("the scope is named in the heading:\n%s", text)
	}
	for _, l := range strings.Split(text, "\n") {
		if n := utf8.RuneCountInString(l); n > 80 {
			t.Errorf("line is %d cells wide at width 80: %q", n, l)
		}
	}
}

func TestRenderEmptyAndStyle(t *testing.T) {
	empty := &storage.PlanView{WeekStart: "2026-12-07", WeekEnd: "2026-12-13", Week: "2026-W50", Today: "2026-12-09"}
	if text := Text(Render(empty, Options{})); !strings.Contains(text, "nothing planned") {
		t.Errorf("an empty plan says so:\n%s", text)
	}
	styled := Text(Render(view(), Options{Style: func(tok Token, s string) string {
		if tok == Today {
			return "<today>" + s + "</today>"
		}
		return s
	}}))
	if !strings.Contains(styled, "<today>") {
		t.Errorf("the style hook is applied:\n%s", styled)
	}
}

func TestRenderCursorAndHeader(t *testing.T) {
	lines := Render(view(), Options{Selected: func(r *storage.PlanRow) bool { return r.ID == "p3" }})
	headers := 0
	for i, l := range lines {
		if l.Header {
			headers++
			if !strings.Contains(l.Text, "[Wed]") || !strings.Contains(lines[i+1].Text, "9.12") {
				t.Errorf("the header line is the weekday row, the dates follow: %q / %q", l.Text, lines[i+1].Text)
			}
		}
	}
	if headers != 1 {
		t.Errorf("exactly one header line, got %d", headers)
	}
	if got := lineOf(t, lines, "p3"); !strings.HasPrefix(got, "▸ ") {
		t.Errorf("the selected row is led by the cursor: %q", got)
	}
	if got := lineOf(t, lines, "p1"); strings.HasPrefix(got, "▸") {
		t.Errorf("only the selected row carries the cursor: %q", got)
	}
}

func TestRowTitleCarriesTaskAndRefs(t *testing.T) {
	r := row("acme", "p1", "alert screen", storage.PlanSlotWeek, "", storage.PlanOpen)
	r.Task = "acme-12"
	r.Refs = []string{"ACME-253", "https://example.com/mr/1"}
	r.Moves = 3
	got := rowTitle(r)
	if got != "(moved 3x) alert screen [acme-12, ACME-253]" {
		t.Errorf("rowTitle = %q", got)
	}
}

// An item taking several days draws its mark on each of them, joined by a
// line; the selected row's empty cells carry the cursor token.
func TestRenderSeveralDaysAndRowHighlight(t *testing.T) {
	v := view()
	span := row("acme", "p7", "the long one", storage.PlanSlotDay, "2026-12-08", storage.PlanOpen)
	span.DayTo = "2026-12-10"
	v.Rows = append(v.Rows, span)
	lines := Render(v, Options{Width: 120})
	l := lineOf(t, lines, "p7")
	if !strings.Contains(l, "●─────●─────●") {
		t.Errorf("three joined days expected: %q", l)
	}
	if strings.Count(l, "●") != 3 {
		t.Errorf("a mark per day: %q", l)
	}
	if !strings.Contains(Text(lines), Legend) {
		t.Error("the legend must name the marks")
	}

	styled := Render(v, Options{Width: 120,
		Selected: func(r *storage.PlanRow) bool { return r.ID == "p7" },
		Style: func(tok Token, s string) string {
			if tok == Cursor {
				return "<" + s + ">"
			}
			return s
		}})
	var sel, other string
	for _, ln := range styled {
		if ln.Row != nil && ln.Row.ID == "p7" {
			sel = ln.Text
		}
		if ln.Row != nil && ln.Row.ID == "p3" {
			other = ln.Text
		}
	}
	// lead, id, title + the 2 empty day cells and the week cell.
	if strings.Count(sel, "<") != 6 || !strings.Contains(sel, "<  ·   >") {
		t.Errorf("the selected row's empty cells must be highlighted: %q", sel)
	}
	if strings.Contains(other, "<") {
		t.Errorf("another row must not be: %q", other)
	}
}
