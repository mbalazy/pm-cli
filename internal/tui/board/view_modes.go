package board

import (
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/lipgloss"
	"github.com/mbalazy/pm-cli/internal/storage"
)

func renderProjectInfo(proj *storage.Project, slug string, termWidth int) string {
	var sb strings.Builder
	name := proj.Name
	if name == "" {
		name = slug
	}
	fmt.Fprintf(&sb, "# %s\n", name)
	if proj.Stack != "" {
		fmt.Fprintf(&sb, "\n**Stack:** %s\n", proj.Stack)
	}
	if proj.Notes != "" {
		fmt.Fprintf(&sb, "\n**Notes:** %s\n", proj.Notes)
	}
	if proj.Repo != "" {
		fmt.Fprintf(&sb, "\n**Repo:** %s\n", proj.Repo)
	}
	if proj.Path != "" {
		fmt.Fprintf(&sb, "\n**Path:** %s\n", proj.Path)
	}
	if len(proj.Tags) > 0 {
		fmt.Fprintf(&sb, "\n**Tags:** %s\n", strings.Join(proj.Tags, ", "))
	}
	statuses := proj.GetStatuses()
	var statusNames []string
	for _, s := range statuses {
		statusNames = append(statusNames, string(s))
	}
	fmt.Fprintf(&sb, "\n**Statuses:** %s\n", strings.Join(statusNames, " → "))
	if len(proj.Links) > 0 {
		var parts []string
		for name, url := range proj.Links {
			parts = append(parts, fmt.Sprintf("[%s](%s)", name, url))
		}
		fmt.Fprintf(&sb, "\n**Links:** %s\n", strings.Join(parts, " | "))
	}

	contentWidth := termWidth - 4
	if contentWidth > 100 {
		contentWidth = 100
	}
	r, err := glamour.NewTermRenderer(
		glamour.WithStylePath("dark"),
		glamour.WithWordWrap(contentWidth),
	)
	if err != nil {
		return sb.String()
	}
	rendered, err := r.Render(sb.String())
	if err != nil {
		return sb.String()
	}

	pad := (termWidth - contentWidth) / 2
	if pad < 0 {
		pad = 0
	}
	style := lipgloss.NewStyle().PaddingLeft(pad)
	return style.Render(rendered)
}

func (m Model) viewArchive() string {
	var sb strings.Builder

	sb.WriteString(titleStyle.Render("pm archive"))
	sb.WriteString("\n")

	// project tabs
	sb.WriteString(m.renderTabs(false))
	sb.WriteString("\n\n")

	tasks := m.archivedTasks()
	if len(tasks) == 0 {
		sb.WriteString(helpStyle.Render("  No archived tasks."))
		sb.WriteString("\n")
	} else {
		listHeight := m.height - 10
		if listHeight < 3 {
			listHeight = 3
		}
		cardWidth := m.width - 8
		if cardWidth > 100 {
			cardWidth = 100
		}
		if cardWidth < 20 {
			cardWidth = 20 // a very narrow terminal clips, but must not panic
		}
		for i, t := range tasks {
			if i >= listHeight {
				break
			}
			isSelected := i == m.archiveCursor
			card := renderCard(t, cardWidth, isSelected, "", "")
			sb.WriteString(lipgloss.NewStyle().PaddingLeft(2).Render(card))
			sb.WriteString("\n")
		}
	}

	// confirmation prompt
	if m.confirmAction != "" {
		sb.WriteString("\n")
		prompt := "  press X again to delete"
		sb.WriteString(lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#FF0000", Dark: "#FF6666"}).Render(prompt))
		sb.WriteString("\n")
	}

	sb.WriteString("\n")
	help := helpStyle.Render("archived: " + fmt.Sprint(len(tasks)) + "  ↑/↓ navigate  r restore  u undo  X delete  o detail  esc back")
	sb.WriteString(help)

	return m.applyToast(sb.String())
}

// pickerWindow cuts the picker's list to height lines around the cursor and
// reports how many projects are left out above and below. A list that does not
// fit gets one line less, reserved for the caller's "more below" indicator. The
// window is derived from the cursor alone, so filtering, hiding and reordering
// have no scroll offset to keep in step.
func pickerWindow(lines []string, itemLines []int, cursor, height int) (window []string, above, below int) {
	if len(lines) <= height {
		return lines, 0, 0
	}
	height--
	cursorLine := 0
	if cursor < len(itemLines) {
		cursorLine = itemLines[cursor]
	}
	start := max(0, min(cursorLine-height/2, len(lines)-height))
	end := start + height
	for _, l := range itemLines {
		if l < start {
			above++
		} else if l >= end {
			below++
		}
	}
	return lines[start:end], above, below
}

func (m Model) viewProjectPicker() string {
	title := lipgloss.NewStyle().Bold(true).Foreground(highlight).Render("Projects")
	dimStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#A49FA5", Dark: "#777777"})
	hiddenDimStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#888888", Dark: "#444444"})

	items := m.filteredPickerItems()

	const leftWidth = 40

	// --- LEFT PANEL: project list ---
	var leftLines []string
	itemLines := make([]int, 0, len(items)) // line index of each project; the hidden separator takes lines too

	lastWasVisible := true
	for i, item := range items {
		if lastWasVisible && item.hidden {
			leftLines = append(leftLines, "")
			leftLines = append(leftLines, dimStyle.Render("  -- hidden --"))
			lastWasVisible = false
		}

		prefix := "  "
		style := dimStyle
		if i == m.pickerCursor {
			prefix = "> "
			style = lipgloss.NewStyle().Bold(true).Foreground(special)
		} else if item.hidden {
			style = hiddenDimStyle
		}

		count := fmt.Sprintf(" %d", item.taskCount)
		maxName := leftWidth - 4 - len(count) // prefix + count + margin
		label := truncateWidth(item.name, maxName)

		line := style.Render(prefix+label) + dimStyle.Render(count)
		itemLines = append(itemLines, len(leftLines))
		leftLines = append(leftLines, line)
		if !item.hidden {
			lastWasVisible = true
		}
	}

	if len(items) == 0 {
		leftLines = append(leftLines, dimStyle.Render("  no matches"))
	}

	// --- RIGHT PANEL: detail for cursor item ---
	var rightLines []string
	if m.pickerCursor < len(items) {
		item := items[m.pickerCursor]
		nameStyle := lipgloss.NewStyle().Bold(true).Foreground(highlight)
		labelStyle := lipgloss.NewStyle().Bold(true)

		// name + slug
		nameLabel := item.name
		if item.name != item.slug {
			nameLabel += dimStyle.Render(" (" + item.slug + ")")
		}
		rightLines = append(rightLines, nameStyle.Render(nameLabel))

		// stack
		if item.stack != "" {
			rightLines = append(rightLines, dimStyle.Render(item.stack))
		}

		// status counts
		if len(item.statusCounts) > 0 {
			rightLines = append(rightLines, "")
			var counts []string
			for _, s := range item.statuses {
				c := item.statusCounts[s]
				if c > 0 {
					counts = append(counts, fmt.Sprintf("%s %d", s, c))
				}
			}
			if len(counts) > 0 {
				rightLines = append(rightLines, strings.Join(counts, "  "))
			}
		} else {
			rightLines = append(rightLines, "")
			rightLines = append(rightLines, dimStyle.Render("No tasks"))
		}

		// path + repo
		if item.path != "" || item.repo != "" {
			rightLines = append(rightLines, "")
			if item.path != "" {
				rightLines = append(rightLines, labelStyle.Render("Path: ")+dimStyle.Render(shortenPath(item.path)))
			}
			if item.repo != "" {
				rightLines = append(rightLines, labelStyle.Render("Repo: ")+dimStyle.Render(item.repo))
			}
		}

		// links
		if len(item.links) > 0 {
			rightLines = append(rightLines, "")
			var names []string
			for k := range item.links {
				names = append(names, k)
			}
			sort.Strings(names)
			rightLines = append(rightLines, labelStyle.Render("Links: ")+dimStyle.Render(strings.Join(names, ", ")))
		}

		// tags
		if len(item.tags) > 0 {
			rightLines = append(rightLines, labelStyle.Render("Tags: ")+dimStyle.Render(strings.Join(item.tags, ", ")))
		}

		// last updated
		if item.lastUpdated != "" {
			rightLines = append(rightLines, "")
			rightLines = append(rightLines, dimStyle.Render("Updated: "+relativeTime(item.lastUpdated)))
		}

		// hidden indicator
		if item.hidden {
			rightLines = append(rightLines, "")
			rightLines = append(rightLines, hiddenDimStyle.Render("(hidden from tab bar)"))
		}
	}

	// --- COMBINE PANELS ---
	// Fixed content height (excluding footer), less on a terminal too short for
	// it: the box adds 6 lines (border, padding, blank + footer).
	const panelHeight = 20
	maxH := max(5, min(panelHeight, m.height-6))
	list, above, below := pickerWindow(leftLines, itemLines, m.pickerCursor, maxH-2)
	aboveLine := ""
	if above > 0 {
		aboveLine = helpStyle.Render(fmt.Sprintf("  ▲ %d more", above))
	}
	leftLines = append([]string{title, aboveLine}, list...)
	if below > 0 {
		leftLines = append(leftLines, helpStyle.Render(fmt.Sprintf("  ▼ %d more", below)))
	}
	if len(rightLines) > maxH {
		rightLines = rightLines[:maxH]
	}
	// pad to fixed height
	for len(leftLines) < maxH {
		leftLines = append(leftLines, "")
	}
	for len(rightLines) < maxH {
		rightLines = append(rightLines, "")
	}

	// build separator column
	sepLines := make([]string, maxH)
	for i := range sepLines {
		sepLines[i] = dimStyle.Render(" │ ")
	}

	// pad both columns to fixed width
	const rightWidth = 40
	for i, l := range leftLines {
		plain := stripANSI(l)
		pad := leftWidth - lipgloss.Width(plain)
		if pad > 0 {
			leftLines[i] = l + strings.Repeat(" ", pad)
		}
	}
	for i, l := range rightLines {
		plain := stripANSI(l)
		if lipgloss.Width(plain) > rightWidth {
			// Truncate the PLAIN text (styling is dropped for this line): slicing
			// the styled string by a plain-text index cuts mid-ANSI-sequence and
			// bleeds garbage into the rest of the panel.
			rightLines[i] = truncateWidth(plain, rightWidth)
		} else {
			pad := rightWidth - lipgloss.Width(plain)
			if pad > 0 {
				rightLines[i] = l + strings.Repeat(" ", pad)
			}
		}
	}

	leftCol := strings.Join(leftLines, "\n")
	sepCol := strings.Join(sepLines, "\n")
	rightCol := strings.Join(rightLines, "\n")

	content := lipgloss.JoinHorizontal(lipgloss.Top, leftCol, sepCol, rightCol)

	// footer
	var footer string
	if m.pickerInput.Focused() {
		footer = m.pickerInput.View()
	} else if m.pickerFilter != "" {
		footer = helpStyle.Render(fmt.Sprintf("filter: %q  / edit  esc close", m.pickerFilter))
	} else {
		footer = helpStyle.Render("enter switch  space hide  C-j/k reorder  / filter  y path  Y yank  c claude  i info  esc")
	}

	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(highlight).
		Padding(1, 3).
		Render(content + "\n\n" + footer)

	return m.applyToast(lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, box))
}
