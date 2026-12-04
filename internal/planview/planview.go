// Package planview draws the plan of one week as a matrix: one row per plan
// item, one column per day, then "week" (in the week, no day yet) and "later".
// It is the ONE renderer behind `pm plan` and the board's plan view, so the
// two can never disagree about where an item stands; the placement itself is
// storage.BuildPlanView's.
//
// The output is a list of lines rather than one string because the board
// needs to know which line is which item (cursor, scrolling); the CLI just
// joins them. Colour is the caller's: every piece of a line is tagged with a
// Token and passed through Options.Style.
package planview

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mbalazy/pm-cli/internal/storage"
)

// Token says what a piece of a line is, for the caller's styling.
type Token int

const (
	Plain Token = iota
	Heading
	Project
	Dim
	Today
	Open
	Done
	Dropped
	Date
	Overdue
	// Cursor is the selected row: its mark, its title and the empty cells of
	// its line, so the eye can follow the row to its day.
	Cursor
)

// Line is one rendered line. Row is the item the line stands for, nil for
// headers and blank lines.
type Line struct {
	Text string
	Row  *storage.PlanRow
	// Header marks the first of the two column-header lines (the weekday
	// names; the dates follow), so a scrolling surface can pin them.
	Header bool
}

// Options shapes a render.
type Options struct {
	// Width is the terminal width; 0 = 100.
	Width int
	// Scope is the heading's words for which projects are shown ("all
	// projects", a slug).
	Scope string
	// Style colours a piece; nil = plain text.
	Style func(Token, string) string
	// Selected says which row carries the cursor; nil = none. The selected
	// row is led by "▸" and its title is tagged Cursor.
	Selected func(*storage.PlanRow) bool
}

// lead is the two cells every row starts with.
func (o Options) lead(r *storage.PlanRow) seg {
	if o.Selected != nil && o.Selected(r) {
		return seg{Cursor, "▸ "}
	}
	return seg{Plain, "  "}
}

func (o Options) titleTok(r *storage.PlanRow, tok Token) Token {
	if o.Selected != nil && o.Selected(r) {
		return Cursor
	}
	return tok
}

// Legend names the marks, under every matrix.
const Legend = "● to do · ●──● several days · ◆ fixed date, not a to-do · ✓ done · ✗ dropped"

// Marks in the cells.
const (
	markOpen    = "●"
	markDone    = "✓"
	markDropped = "✗"
	markDate    = "◆"
	markEmpty   = "·"
)

const (
	dayColWidth  = 6
	weekColWidth = 6
	idWidth      = 5
	minTitle     = 16
)

type seg struct {
	tok Token
	s   string
}

func (o Options) join(segs ...seg) string {
	var b strings.Builder
	for _, s := range segs {
		if o.Style != nil && s.tok != Plain && strings.TrimSpace(s.s) != "" {
			b.WriteString(o.Style(s.tok, s.s))
		} else {
			b.WriteString(s.s)
		}
	}
	return strings.TrimRight(b.String(), " ")
}

// pad cuts or fills s to exactly w cells.
func pad(s string, w int) string {
	n := utf8.RuneCountInString(s)
	if n > w {
		if w <= 1 {
			return string([]rune(s)[:w])
		}
		return string([]rune(s)[:w-1]) + "…"
	}
	return s + strings.Repeat(" ", w-n)
}

// center puts s in the middle of w cells.
func center(s string, w int) string {
	n := utf8.RuneCountInString(s)
	if n >= w {
		return pad(s, w)
	}
	left := (w - n) / 2
	return strings.Repeat(" ", left) + s + strings.Repeat(" ", w-n-left)
}

// dayCell is one day's cell of a row. An item taking several days draws a
// line through them: joinLeft / joinRight say whether the day before / after
// belongs to the same item.
func dayCell(mark string, joinLeft, joinRight bool) string {
	left := (dayColWidth - 1) / 2
	right := dayColWidth - 1 - left
	fill := func(n int, on bool) string {
		if on {
			return strings.Repeat("─", n)
		}
		return strings.Repeat(" ", n)
	}
	return fill(left, joinLeft) + mark + fill(right, joinRight)
}

func rowMark(r storage.PlanRow) (string, Token) {
	switch {
	case r.Kind == storage.PlanDate:
		if r.Status == storage.PlanDropped {
			return markDropped, Dropped
		}
		return markDate, Date
	case r.Status == storage.PlanDone:
		return markDone, Done
	case r.Status == storage.PlanDropped:
		return markDropped, Dropped
	}
	return markOpen, Open
}

// Render draws the view. The first lines are the heading and, when there are
// any, the items from earlier weeks; then the matrix, grouped by project.
func Render(v *storage.PlanView, opts Options) []Line {
	width := opts.Width
	if width <= 0 {
		width = 100
	}
	monday, _ := time.ParseInLocation("2006-01-02", v.WeekStart, time.Local)

	// Weekend columns appear only when something stands on them.
	days := 5
	for _, r := range v.Rows {
		if r.Day == "" {
			continue
		}
		if d, err := time.ParseInLocation("2006-01-02", r.Day, time.Local); err == nil {
			if off := int(d.Sub(monday).Hours()/24) + 1; off > days && off <= 7 {
				days = 7
			}
		}
	}
	dayStr := make([]string, days)
	for i := range dayStr {
		dayStr[i] = monday.AddDate(0, 0, i).Format("2006-01-02")
	}
	laterWidth := 16
	matrix := days*dayColWidth + weekColWidth
	titleWidth := width - 2 - idWidth - matrix - laterWidth
	if titleWidth < minTitle {
		laterWidth = 6
		titleWidth = width - 2 - idWidth - matrix - laterWidth
	}
	if titleWidth < minTitle {
		titleWidth = minTitle
	}
	lead := 2 + idWidth + titleWidth

	var out []Line
	add := func(text string) { out = append(out, Line{Text: text}) }

	scope := opts.Scope
	if scope == "" {
		scope = "all projects"
	}
	todayT, _ := time.ParseInLocation("2006-01-02", v.Today, time.Local)
	add(opts.join(
		seg{Heading, fmt.Sprintf("Plan · %s · week %s (%s)", scope, storage.PlanWhenLabel(v.Week, nil), v.Week)},
		seg{Dim, "   today: " + todayT.Format("Mon 2.1")},
	))

	if len(v.Overdue) > 0 {
		add("")
		add(opts.join(seg{Overdue, fmt.Sprintf("From earlier weeks (%d) - move or drop each:", len(v.Overdue))}))
		for i := range v.Overdue {
			r := &v.Overdue[i]
			tail := "was " + r.Label
			if r.Moves > 0 {
				tail += fmt.Sprintf(" · moved %dx", r.Moves)
			}
			projWidth := 0
			proj := ""
			if opts.Scope == "" || strings.Contains(opts.Scope, " ") {
				projWidth = 14
				proj = pad(r.Project, projWidth-1) + " "
			}
			tw := width - 2 - projWidth - idWidth - utf8.RuneCountInString(tail) - 2
			if tw < minTitle {
				tw = minTitle
			}
			out = append(out, Line{Row: r, Text: opts.join(
				opts.lead(r),
				seg{Project, proj},
				seg{Dim, pad(r.ID, idWidth)},
				seg{opts.titleTok(r, Overdue), pad(rowTitle(*r), tw)},
				seg{Dim, "  " + tail},
			)})
		}
	}

	// Column headers: weekday names, then the day of the month.
	add("")
	h1 := []seg{{Plain, strings.Repeat(" ", lead)}}
	h2 := []seg{{Plain, strings.Repeat(" ", lead)}}
	for i := 0; i < days; i++ {
		d := monday.AddDate(0, 0, i)
		tok := Dim
		name := d.Format("Mon")
		if dayStr[i] == v.Today {
			tok = Today
			name = "[" + name + "]"
		}
		h1 = append(h1, seg{tok, center(name, dayColWidth)})
		h2 = append(h2, seg{tok, center(d.Format("2.1"), dayColWidth)})
	}
	h1 = append(h1, seg{Dim, center("week", weekColWidth)}, seg{Dim, " later"})
	out = append(out, Line{Text: opts.join(h1...), Header: true})
	add(opts.join(h2...))

	// Rows, grouped by project: the week's rows first, then the later ones.
	type group struct {
		slug string
		rows []*storage.PlanRow
	}
	var groups []*group
	byslug := map[string]*group{}
	take := func(rows []storage.PlanRow) {
		for i := range rows {
			g := byslug[rows[i].Project]
			if g == nil {
				g = &group{slug: rows[i].Project}
				byslug[g.slug] = g
				groups = append(groups, g)
			}
			g.rows = append(g.rows, &rows[i])
		}
	}
	take(v.Rows)
	take(v.Later)
	// Projects in name order, whichever list introduced them.
	for i := 1; i < len(groups); i++ {
		for j := i; j > 0 && groups[j].slug < groups[j-1].slug; j-- {
			groups[j], groups[j-1] = groups[j-1], groups[j]
		}
	}

	if len(groups) == 0 {
		add("")
		add(opts.join(seg{Dim, "  nothing planned for this week or later - pm plan add \"<text>\" [--when today|week|next|later]"}))
	}
	for _, g := range groups {
		add("")
		head := []seg{{Project, g.slug}}
		if w, ok := v.Windows[g.slug]; ok {
			head = append(head, seg{Dim, fmt.Sprintf(" · %s (%s)", w.Name, windowSpan(w))})
		}
		add(opts.join(head...))
		for _, r := range g.rows {
			mark, tok := rowMark(*r)
			titleTok := Plain
			if r.Status != storage.PlanOpen {
				titleTok = Dim
			}
			// The empty cells of the selected row carry the cursor's colour,
			// so the highlight runs from the title to the mark.
			emptyTok := opts.titleTok(r, Dim)
			segs := []seg{
				opts.lead(r),
				{emptyTok, pad(r.ID, idWidth)},
				{opts.titleTok(r, titleTok), pad(rowTitle(*r), titleWidth)},
			}
			for i := 0; i < days; i++ {
				if !r.OnDay(dayStr[i]) {
					segs = append(segs, seg{emptyTok, center(markEmpty, dayColWidth)})
					continue
				}
				joinLeft := i > 0 && r.OnDay(dayStr[i-1])
				joinRight := i < days-1 && r.OnDay(dayStr[i+1])
				segs = append(segs, seg{tok, dayCell(mark, joinLeft, joinRight)})
			}
			cell, ctok := markEmpty, emptyTok
			if r.Slot == storage.PlanSlotWeek {
				cell, ctok = mark, tok
			}
			segs = append(segs, seg{ctok, center(cell, weekColWidth)})
			if r.Slot == storage.PlanSlotLater {
				label := r.Label
				if label == "later" {
					label = ""
				}
				segs = append(segs, seg{tok, " " + mark}, seg{Dim, " " + pad(label, laterWidth-3)})
			}
			out = append(out, Line{Row: r, Text: opts.join(segs...)})
		}
	}

	add("")
	c := v.Counts
	foot := fmt.Sprintf("open this week %d · today %d · done %d · later %d", c.Week, c.Today, c.Done, c.Later)
	if c.Overdue > 0 {
		foot += fmt.Sprintf(" · from earlier weeks %d", c.Overdue)
	}
	add(opts.join(seg{Dim, foot}))
	add(opts.join(seg{Dim, pad(Legend, min(width, len([]rune(Legend))))}))
	return out
}

// rowTitle is the row's title plus what makes it findable: the task id and
// the refs, in brackets.
func rowTitle(r storage.PlanRow) string {
	title := r.Title
	var extra []string
	if r.Task != "" && !strings.Contains(title, r.Task) {
		extra = append(extra, r.Task)
	}
	for _, ref := range r.Refs {
		if !strings.Contains(title, ref) && !strings.Contains(ref, "://") {
			extra = append(extra, ref)
		}
	}
	if len(extra) > 0 {
		title += " [" + strings.Join(extra, ", ") + "]"
	}
	if r.Moves >= 3 && r.Status == storage.PlanOpen {
		title = fmt.Sprintf("(moved %dx) ", r.Moves) + title
	}
	return title
}

func windowSpan(w storage.PlanWindow) string {
	f, err1 := time.Parse("2006-01-02", w.From)
	t, err2 := time.Parse("2006-01-02", w.To)
	if err1 != nil || err2 != nil {
		return w.From + " - " + w.To
	}
	return fmt.Sprintf("%d.%d-%d.%d", f.Day(), int(f.Month()), t.Day(), int(t.Month()))
}

// Text joins the lines for a plain-text surface.
func Text(lines []Line) string {
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l.Text)
		b.WriteByte('\n')
	}
	return b.String()
}
