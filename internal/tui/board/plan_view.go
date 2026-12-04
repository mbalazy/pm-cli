package board

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/mbalazy/pm-cli/internal/planview"
	"github.com/mbalazy/pm-cli/internal/service"
	"github.com/mbalazy/pm-cli/internal/storage"
	"github.com/mbalazy/pm-cli/internal/tui/common"
)

// The plan view: the week's matrix (internal/planview - the renderer `pm plan`
// prints) with a cursor on it. Rows are plan items, columns are days; h/l walk
// the item under the cursor from column to column, so re-planning a week is a
// handful of keystrokes. Every write goes through the service functions the
// MCP tools call, so the board, the CLI and an agent never disagree about what
// a move or a close means.

// planState is the plan view's cluster.
type planState struct {
	planData *storage.PlanView
	// planProject narrows the view to one project; "" = every active project.
	planProject string
	// planWeek is how many weeks from the current one the view looks at.
	planWeek   int
	planCursor int // index among the lines that carry a row
	planScroll int // first visible line of the body
	// planPrevView is where esc returns (the executorPrevView rule).
	planPrevView view
	// planPrompt is the one-line input under the matrix: "" = closed, "add"
	// or "move".
	planPrompt string
	planInput  textinput.Model
	planErr    string
}

// planChromeLines is everything in the plan view that is not the matrix: the
// prompt/error line and the key line.
const planChromeLines = 2

// openPlanView enters the plan view. From a project tab it opens narrowed to
// that project; from ALL it shows every project.
func (m *Model) openPlanView() {
	m.planPrevView = m.currentView
	m.currentView = viewPlan
	m.planProject = ""
	if m.activeProject > 0 && m.activeProject < len(m.projects) {
		m.planProject = m.projects[m.activeProject]
	}
	m.planWeek = 0
	m.planCursor, m.planScroll = 0, 0
	m.planPrompt, m.planErr = "", ""
	m.confirmAction, m.confirmTaskID = "", ""
	m.refreshPlanView()
	m.planCursorToToday()
}

// refreshPlanView re-reads the plan, keeping the cursor on the item it was on.
func (m *Model) refreshPlanView() {
	var keep string
	if r := m.planSelected(); r != nil {
		keep = r.Project + ":" + r.ID
	}
	opts := storage.PlanViewOptions{}
	if m.planProject != "" {
		opts.Projects = []string{m.planProject}
	}
	if m.planWeek != 0 {
		opts.Week = time.Now().AddDate(0, 0, 7*m.planWeek)
	}
	v, err := storage.BuildPlanView(m.store, opts)
	if err != nil {
		m.planErr = err.Error()
		return
	}
	m.planData = v
	rows := m.planRows()
	if keep != "" {
		for i, r := range rows {
			if r.Project+":"+r.ID == keep {
				m.planCursor = i
				break
			}
		}
	}
	if m.planCursor >= len(rows) {
		m.planCursor = max(0, len(rows)-1)
	}
}

// planCursorToToday puts the cursor on the first open item of today, if any.
func (m *Model) planCursorToToday() {
	if m.planData == nil {
		return
	}
	for i, r := range m.planRows() {
		if r.Day == m.planData.Today && r.Status == storage.PlanOpen {
			m.planCursor = i
			return
		}
	}
}

func (m Model) planLines(selected *storage.PlanRow) []planview.Line {
	if m.planData == nil {
		return nil
	}
	return planview.Render(m.planData, planview.Options{
		Width: m.width,
		Scope: m.planProject,
		Style: planStyle,
		Selected: func(r *storage.PlanRow) bool {
			return selected != nil && r.Project == selected.Project && r.ID == selected.ID
		},
	})
}

// planRows are the items in screen order - the lines the cursor can stand on.
func (m Model) planRows() []*storage.PlanRow {
	var rows []*storage.PlanRow
	for _, l := range m.planLines(nil) {
		if l.Row != nil {
			rows = append(rows, l.Row)
		}
	}
	return rows
}

func (m Model) planSelected() *storage.PlanRow {
	rows := m.planRows()
	if m.planCursor < 0 || m.planCursor >= len(rows) {
		return nil
	}
	return rows[m.planCursor]
}

var (
	planHeadingStyle = lipgloss.NewStyle().Bold(true).Foreground(highlight)
	planProjectStyle = lipgloss.NewStyle().Bold(true).Foreground(special)
	planTodayStyle   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#B8860B", Dark: "#F5C542"})
	planOpenStyle    = lipgloss.NewStyle().Bold(true)
	planDoneStyle    = lipgloss.NewStyle().Foreground(special)
	planDroppedStyle = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#B03A3A", Dark: "#8A4A4A"})
	planDateStyle    = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#8E44AD", Dark: "#C792EA"})
	planOverdueStyle = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#C0392B", Dark: "#FF6B6B"})
	planCursorStyle  = lipgloss.NewStyle().Bold(true).Foreground(highlight)
)

func planStyle(tok planview.Token, s string) string {
	switch tok {
	case planview.Heading:
		return planHeadingStyle.Render(s)
	case planview.Project:
		return planProjectStyle.Render(s)
	case planview.Dim:
		return helpStyle.Render(s)
	case planview.Today:
		return planTodayStyle.Render(s)
	case planview.Open:
		return planOpenStyle.Render(s)
	case planview.Done:
		return planDoneStyle.Render(s)
	case planview.Dropped:
		return planDroppedStyle.Render(s)
	case planview.Date:
		return planDateStyle.Render(s)
	case planview.Overdue:
		return planOverdueStyle.Render(s)
	case planview.Cursor:
		return planCursorStyle.Render(s)
	}
	return s
}

func (m Model) viewPlan() string {
	budget := m.height - planChromeLines
	if budget < 1 {
		budget = 1
	}
	lines := m.planLines(m.planSelected())

	// Which line is the cursor's, and where the column header sits.
	cursorLine, headerLine := -1, -1
	n := 0
	for i, l := range lines {
		if l.Header && headerLine < 0 {
			headerLine = i
		}
		if l.Row != nil {
			if n == m.planCursor {
				cursorLine = i
			}
			n++
		}
	}

	// Scroll so the cursor's line is inside the window. Once the column header
	// has scrolled off, it is pinned on top - a matrix without its header is a
	// column of dots.
	start := m.planScroll
	if start > len(lines)-budget {
		start = len(lines) - budget
	}
	if start < 0 {
		start = 0
	}
	pinned := func(s int) int {
		if headerLine >= 0 && s > headerLine {
			return 2
		}
		return 0
	}
	if cursorLine >= 0 {
		if cursorLine < start+pinned(start) {
			start = cursorLine - pinned(cursorLine)
			if start < 0 {
				start = 0
			}
		}
		for cursorLine >= start+budget-pinned(start) && start < len(lines)-1 {
			start++
		}
	}

	var body []string
	if p := pinned(start); p > 0 {
		body = append(body, lines[headerLine].Text, lines[headerLine+1].Text)
	}
	for i := start + len(body); i < len(lines) && len(body) < budget; i++ {
		body = append(body, lines[i].Text)
	}
	for len(body) < budget {
		body = append(body, "")
	}

	status := ""
	switch {
	case m.planPrompt != "":
		status = m.planInput.View()
	case m.planErr != "":
		status = planOverdueStyle.Render(truncateWidth(m.planErr, m.width))
	}
	keys := "esc back · j/k item · o open task · h/l move a day · < > shorter/longer · t today · n next week · m move to… · d done · x drop · a add · tab project · [ ] week"
	if m.planPrompt != "" {
		keys = "enter confirm · esc cancel"
		if m.planPrompt == "move" {
			keys += " · today, tomorrow, mon, fri, mon..wed (several days), week, next, month, later, YYYY-MM-DD, YYYY-Www, @window"
		}
	}
	body = append(body, status, helpStyle.Render(truncateWidth(keys, m.width)))
	if h := m.height; h > 0 && len(body) > h {
		body = body[len(body)-h:]
	}
	return m.applyToast(strings.Join(body, "\n"))
}

func (m *Model) planToast(msg string) {
	m.toastMsg = msg
	m.toastExpiry = time.Now().Add(3 * time.Second)
}

// planApply runs one write on the item under the cursor and re-reads.
func (m *Model) planApply(in service.PlanUpdateInput, done string) {
	r := m.planSelected()
	if r == nil {
		return
	}
	in.Project, in.ID = r.Project, r.ID
	res, err := service.PlanUpdate(m.store, in)
	if err != nil {
		m.planErr = err.Error()
		return
	}
	m.planErr = ""
	msg := fmt.Sprintf("%s: %s", done, res.Window)
	if res.Note != "" {
		msg += " - " + res.Note
	}
	m.planToast(msg)
	m.refreshPlanView()
}

// planColumns is the walk h/l take: the days on screen, then the week, then
// later - as windows of the VIEWED week.
func (m Model) planColumns() []string {
	if m.planData == nil {
		return nil
	}
	monday, err := time.ParseInLocation("2006-01-02", m.planData.WeekStart, time.Local)
	if err != nil {
		return nil
	}
	days := 5
	for _, r := range m.planData.Rows {
		if r.Day == "" {
			continue
		}
		if d, err := time.ParseInLocation("2006-01-02", r.Day, time.Local); err == nil && d.Sub(monday) >= 5*24*time.Hour {
			days = 7
		}
	}
	cols := make([]string, 0, days+2)
	for i := 0; i < days; i++ {
		cols = append(cols, monday.AddDate(0, 0, i).Format("2006-01-02"))
	}
	return append(cols, m.planData.Week, storage.PlanLater)
}

// planShift moves the item under the cursor one column left or right. An item
// from earlier weeks, or one standing beyond the week, enters the matrix at
// the week column - the decision "this week" - and walks on from there.
func (m *Model) planShift(dir int) {
	r := m.planSelected()
	cols := m.planColumns()
	if r == nil || len(cols) == 0 {
		return
	}
	if r.Status != storage.PlanOpen {
		m.planErr = "a closed item does not move - reopen it first (d)"
		return
	}
	// An item taking several days moves as a whole, a day at a time.
	if from, to, ok := storage.PlanDays(r.When); ok {
		when := storage.PlanDaysString(from.AddDate(0, 0, dir), to.AddDate(0, 0, dir))
		m.planApply(service.PlanUpdateInput{When: &when}, "moved")
		return
	}
	week, later := len(cols)-2, len(cols)-1
	at := -1
	switch r.Slot {
	case storage.PlanSlotDay:
		for i, c := range cols[:week] {
			if c == r.Day {
				at = i
			}
		}
	case storage.PlanSlotWeek:
		at = week
	case storage.PlanSlotLater:
		at = later
	}
	var to int
	switch {
	case at < 0: // from earlier weeks
		to = week
	case at == later && dir > 0:
		return
	default:
		to = at + dir
	}
	if to < 0 || to > later {
		return
	}
	if r.Kind == storage.PlanDate && to >= week {
		m.planErr = "a date stands on a day"
		return
	}
	when := cols[to]
	m.planApply(service.PlanUpdateInput{When: &when}, "moved")
}

// planResize makes the item under the cursor a day longer or shorter: a day
// becomes two days, two days shrink back to one. Only an item standing on a
// day has a length.
func (m *Model) planResize(dir int) {
	r := m.planSelected()
	if r == nil {
		return
	}
	if r.Status != storage.PlanOpen || r.Kind == storage.PlanDate {
		m.planErr = "only an open to-do has a length"
		return
	}
	from, to, ok := storage.PlanDays(r.When)
	if !ok {
		if r.Slot != storage.PlanSlotDay || r.DayTo != "" {
			m.planErr = "put the item on a day first (h/l or t), then make it longer"
			return
		}
		d, err := time.ParseInLocation("2006-01-02", r.Day, time.Local)
		if err != nil {
			return
		}
		from, to = d, d
	}
	to = to.AddDate(0, 0, dir)
	if to.Before(from) {
		return
	}
	when := storage.PlanDaysString(from, to)
	m.planApply(service.PlanUpdateInput{When: &when}, "now")
}

// planOpenTask opens the detail of the task the item under the cursor stands
// for; esc there returns to the plan.
func (m *Model) planOpenTask() {
	r := m.planSelected()
	if r == nil {
		return
	}
	if r.Task == "" {
		m.planErr = "this item is not a pm task - nothing to open"
		return
	}
	t, err := m.store.FindTaskExact(r.Project, r.Task)
	if err != nil {
		m.planErr = err.Error()
		return
	}
	m.planErr = ""
	m.previousView = viewPlan
	m.currentView = viewDetail
	m.openDetailTask(t)
}

func (m *Model) openPlanPrompt(kind string) tea.Cmd {
	ti := textinput.New()
	ti.CharLimit = 200
	switch kind {
	case "add":
		ti.Prompt = "Add to " + m.planAddProject() + ": "
	case "move":
		ti.Prompt = "Move to: "
	}
	ti.Focus()
	m.planInput = ti
	m.planPrompt = kind
	m.planErr = ""
	return ti.Cursor.BlinkCmd()
}

// planAddProject is the project a new item goes to: the one the view is
// narrowed to, else the project of the item under the cursor.
func (m Model) planAddProject() string {
	if m.planProject != "" {
		return m.planProject
	}
	if r := m.planSelected(); r != nil {
		return r.Project
	}
	return ""
}

func (m Model) updatePlanPrompt(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, common.Keys.Escape):
		m.planPrompt = ""
		return m, nil
	case key.Matches(msg, common.Keys.Enter):
		val := strings.TrimSpace(m.planInput.Value())
		kind := m.planPrompt
		m.planPrompt = ""
		if val == "" {
			return m, nil
		}
		switch kind {
		case "add":
			// A new item lands in the viewed week, on the day under the
			// cursor when the cursor stands on one - "add next to this".
			when := ""
			if m.planData != nil {
				when = m.planData.Week
			}
			res, err := service.PlanAdd(m.store, service.PlanAddInput{Project: m.planAddProject(), Text: val, When: when})
			if err != nil {
				m.planErr = err.Error()
				return m, nil
			}
			m.planErr = ""
			m.planToast("added " + res.Item.ID + ": " + res.Window)
			m.refreshPlanView()
			for i, r := range m.planRows() {
				if r.Project == res.Project && r.ID == res.Item.ID {
					m.planCursor = i
				}
			}
		case "move":
			m.planApply(service.PlanUpdateInput{When: &val}, "moved")
		}
		return m, nil
	}
	var cmd tea.Cmd
	m.planInput, cmd = m.planInput.Update(msg)
	return m, cmd
}

func (m Model) updatePlan(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.planPrompt != "" {
		return m.updatePlanPrompt(msg)
	}
	rows := len(m.planRows())
	switch {
	case key.Matches(msg, common.Keys.Escape), key.Matches(msg, common.Keys.Quit),
		key.Matches(msg, common.Keys.FocusView):
		m.currentView = m.planPrevView
		// The board's focus marks are today's plan items: re-derive them.
		m.reload()
		return m, nil

	case key.Matches(msg, common.Keys.Up):
		if m.planCursor > 0 {
			m.planCursor--
		}
	case key.Matches(msg, common.Keys.Down):
		if m.planCursor < rows-1 {
			m.planCursor++
		}
	case key.Matches(msg, common.Keys.JumpTop):
		m.planCursor = 0
	case key.Matches(msg, common.Keys.JumpBottom):
		m.planCursor = max(0, rows-1)
	case key.Matches(msg, common.Keys.HalfDown):
		m.planCursor = min(m.planCursor+max(1, (m.height-planChromeLines)/2), max(0, rows-1))
	case key.Matches(msg, common.Keys.HalfUp):
		m.planCursor = max(m.planCursor-max(1, (m.height-planChromeLines)/2), 0)

	case key.Matches(msg, common.Keys.Open), key.Matches(msg, common.Keys.Enter):
		m.planOpenTask()
	case msg.String() == ">":
		m.planResize(+1)
	case msg.String() == "<":
		m.planResize(-1)

	case key.Matches(msg, common.Keys.Left):
		m.planShift(-1)
	case key.Matches(msg, common.Keys.Right):
		m.planShift(+1)

	case key.Matches(msg, common.Keys.Focus): // t = today
		when := "today"
		m.planApply(service.PlanUpdateInput{When: &when}, "moved")
	case msg.String() == "n":
		when := "next"
		m.planApply(service.PlanUpdateInput{When: &when}, "moved")
	case key.Matches(msg, common.Keys.Move):
		if m.planSelected() != nil {
			cmd := m.openPlanPrompt("move")
			return m, cmd
		}

	case key.Matches(msg, common.Keys.Done):
		if r := m.planSelected(); r != nil {
			st, word := storage.PlanDone, "done"
			if r.Status != storage.PlanOpen {
				st, word = storage.PlanOpen, "reopened"
			}
			m.planApply(service.PlanUpdateInput{Status: &st}, word)
		}
	case key.Matches(msg, common.Keys.Executor): // x = drop
		st := storage.PlanDropped
		m.planApply(service.PlanUpdateInput{Status: &st}, "dropped")

	case key.Matches(msg, common.Keys.Add):
		if m.planAddProject() == "" {
			m.planErr = "no project to add to - narrow the view to one with tab"
			return m, nil
		}
		cmd := m.openPlanPrompt("add")
		return m, cmd

	case key.Matches(msg, common.Keys.Tab), key.Matches(msg, common.Keys.ShiftTab):
		m.planCycleProject(key.Matches(msg, common.Keys.ShiftTab))
	case msg.String() == "]":
		m.planWeek++
		m.refreshPlanView()
	case msg.String() == "[":
		m.planWeek--
		m.refreshPlanView()
	case msg.String() == "0", msg.String() == "w":
		m.planWeek = 0
		m.refreshPlanView()
	case key.Matches(msg, common.Keys.Restore): // r = refresh
		m.planErr = ""
		m.refreshPlanView()
	}
	return m, nil
}

// planCycleProject steps the view through "all projects" and each project.
func (m *Model) planCycleProject(back bool) {
	if len(m.projects) == 0 {
		return
	}
	at := 0
	for i, p := range m.projects {
		if p == m.planProject {
			at = i
		}
	}
	if back {
		at = (at - 1 + len(m.projects)) % len(m.projects)
	} else {
		at = (at + 1) % len(m.projects)
	}
	m.planProject = m.projects[at]
	if m.planProject == "all" {
		m.planProject = ""
	}
	m.planCursor, m.planScroll = 0, 0
	m.refreshPlanView()
}
