package board

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// TestProjectPickerPadsByDisplayWidthNotByteLength covers the picker half of
// pm-cli-67-2: viewProjectPicker sized its two columns with len(plain) (BYTES)
// instead of lipgloss.Width (display cells), so a project whose name or path
// carries diacritics measured wider than it renders.
//
// The observable symptom is not misalignment - lipgloss.JoinHorizontal re-pads
// every line of a block to that block's widest line, which repairs an
// under-padded line on its own (verified by diffing the rendered picker with
// and without the fix: byte-identical while the Ascii color profile is in
// effect). What survives that repair is the right panel's truncation branch:
// a line whose BYTE length passes rightWidth while its display width does not
// is rerendered from its plain text, dropping the label's bold and the value's
// dim colour. So the assertion is on styling, not on geometry, and the test
// forces a real colour profile - under the test default (Ascii) lipgloss emits
// no escapes at all and there is nothing to lose.
//
// Both fixtures below are the same string in display cells and differ only in
// bytes, so an unbugged renderer must style them identically.
func TestProjectPickerPadsByDisplayWidthNotByteLength(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(old)

	const (
		asciiName = "Zazolc gesla jazn"
		asciiPath = "/tmp/zazolc-gesla-jazn-projekt"
		plName    = "Zażółć gęślą jaźń"
		plPath    = "/tmp/zażółć-gęślą-jaźń-projekt"
	)
	if lipgloss.Width(plPath) != lipgloss.Width(asciiPath) {
		t.Fatalf("fixture broken: paths render %d vs %d cells, want equal", lipgloss.Width(plPath), lipgloss.Width(asciiPath))
	}
	if len(plPath) <= len(asciiPath) {
		t.Fatalf("fixture broken: %d bytes vs %d, want the diacritic path to be the longer one", len(plPath), len(asciiPath))
	}

	render := func(name, path string) string {
		m := Model{width: 120, height: 40}
		m.projectPicker = true
		m.pickerItems = []pickerItem{{slug: "p", name: name, stack: "Go", taskCount: 3, path: path}}
		return m.viewProjectPicker()
	}

	asciiSeqs := ansiRegexp.FindAllString(render(asciiName, asciiPath), -1)
	plSeqs := ansiRegexp.FindAllString(render(plName, plPath), -1)

	if len(asciiSeqs) == 0 {
		t.Fatal("no ANSI sequences in the rendered picker - the colour profile did not take effect")
	}
	if !slices.Equal(asciiSeqs, plSeqs) {
		t.Errorf("picker styling differs between an ASCII and a diacritic project of the same display width: %d sequences vs %d",
			len(asciiSeqs), len(plSeqs))
	}
}

// The panel has a fixed height, so a list longer than it must scroll with the
// cursor: every project has to be visible while it is the selected one.
func TestProjectPickerKeepsCursorVisible(t *testing.T) {
	for _, height := range []int{16, 24, 40} {
		for _, n := range []int{3, 17, 18, 19, 30} {
			t.Run(fmt.Sprintf("height %d, %d projects", height, n), func(t *testing.T) {
				m := Model{width: 120, height: height}
				for i := range n {
					m.pickerItems = append(m.pickerItems, pickerItem{
						slug: fmt.Sprintf("p%02d", i), name: fmt.Sprintf("proj-%02d", i), hidden: i >= n-2,
					})
				}
				for c := range n {
					m.pickerCursor = c
					out := stripANSI(m.viewProjectPicker())
					if want := fmt.Sprintf("> proj-%02d", c); !strings.Contains(out, want) {
						t.Fatalf("cursor %d: %q not on screen:\n%s", c, want, out)
					}
					if got := strings.Count(out, "\n") + 1; got != height {
						t.Fatalf("cursor %d: rendered %d lines, want %d", c, got, height)
					}
				}
			})
		}
	}
}

func TestPickerWindowCountsProjectsNotLines(t *testing.T) {
	// Six projects, with a two-line separator before the last two.
	lines := []string{"a", "b", "c", "d", "", "-- hidden --", "e", "f"}
	itemLines := []int{0, 1, 2, 3, 6, 7}
	tests := []struct {
		name                 string
		cursor, height       int
		first, last          string
		wantAbove, wantBelow int
	}{
		{"fits", 5, 8, "a", "f", 0, 0},
		{"top", 0, 5, "a", "d", 0, 2},
		{"bottom", 5, 5, "", "f", 4, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w, above, below := pickerWindow(lines, itemLines, tt.cursor, tt.height)
			if w[0] != tt.first || w[len(w)-1] != tt.last || above != tt.wantAbove || below != tt.wantBelow {
				t.Errorf("got %q above=%d below=%d", w, above, below)
			}
		})
	}
}
