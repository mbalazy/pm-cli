package board

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The suite describes the board outside any multiplexer unless a test sets
// one. Run from a Tern pane it would otherwise inherit TERN_PANE and grow
// the new-window items everywhere.
func TestMain(m *testing.M) {
	os.Unsetenv("TERN_PANE")
	os.Unsetenv("TERN_EXE")
	os.Exit(m.Run())
}

const fakeTern = `#!/bin/sh
for a in "$@"; do printf '%s\037' "$a" >> "$FAKE_TERN_LOG"; done
printf '\036' >> "$FAKE_TERN_LOG"
case "$1" in
ls) echo '{"sessions":[{"name":"other","tabs":[{"blocks":[{"id":7}]}]},{"name":"acme","tabs":[{"blocks":[{"id":41},{"id":42}]}]}]}' ;;
new) if [ -f "$FAKE_TERN_FAIL" ]; then echo boom >&2; exit 1; fi; echo '{"session":1,"tab":2,"block":99}' ;;
esac
exit 0
`

func fakeTernRig(t *testing.T) (log, fail string) {
	t.Helper()
	bin := t.TempDir()
	exe := filepath.Join(bin, "tern")
	if err := os.WriteFile(exe, []byte(fakeTern), 0o755); err != nil {
		t.Fatal(err)
	}
	log, fail = filepath.Join(bin, "tern.log"), filepath.Join(bin, "fail")
	t.Setenv("FAKE_TERN_LOG", log)
	t.Setenv("FAKE_TERN_FAIL", fail)
	t.Setenv("TMUX", "")
	t.Setenv("TERN_EXE", exe)
	t.Setenv("TERN_PANE", "42")
	return log, fail
}

func ternCalls(t *testing.T, log string) [][]string {
	t.Helper()
	raw, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	var calls [][]string
	for _, c := range strings.Split(strings.TrimSuffix(string(raw), "\x1e"), "\x1e") {
		calls = append(calls, strings.Split(strings.TrimSuffix(c, "\x1f"), "\x1f"))
	}
	return calls
}

func TestMuxKind(t *testing.T) {
	cases := []struct {
		name, tmux, pane, exe, want string
	}{
		{"nothing", "", "", "", muxNone},
		{"tmux", "/tmp/tmux-1000/default,1,0", "", "", muxTmux},
		{"tern", "", "42", "/bin/sh", muxTern},
		{"tmux inside a tern pane", "/tmp/tmux-1000/default,1,0", "42", "/bin/sh", muxTmux},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("TMUX", c.tmux)
			t.Setenv("TERN_PANE", c.pane)
			t.Setenv("TERN_EXE", c.exe)
			if got := muxKind(); got != c.want {
				t.Fatalf("muxKind() = %q, want %q", got, c.want)
			}
		})
	}
}

func TestTernNewTab(t *testing.T) {
	t.Run("opens the tab in the board's session and names it", func(t *testing.T) {
		log, _ := fakeTernRig(t)
		sess, err := muxNewWindow("cc:ab12:acme-1", "cd /x && claude")
		if err != nil || sess != "acme" {
			t.Fatalf("sess = %q, err = %v", sess, err)
		}
		calls := ternCalls(t, log)
		want := [][]string{
			{"ls", "--json"},
			{"new", "tab", "acme", "--json", "--", "sh", "-c", "cd /x && claude"},
			{"rename", "99", "cc:ab12:acme-1"},
		}
		if len(calls) != len(want) {
			t.Fatalf("calls = %q, want %q", calls, want)
		}
		for i := range want {
			if strings.Join(calls[i], "\x1f") != strings.Join(want[i], "\x1f") {
				t.Errorf("call %d = %q, want %q", i, calls[i], want[i])
			}
		}
	})

	t.Run("a failed launch surfaces tern's message", func(t *testing.T) {
		_, fail := fakeTernRig(t)
		if err := os.WriteFile(fail, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := muxNewWindow("cc:ab12:acme-1", "true"); err == nil || err.Error() != "boom" {
			t.Fatalf("err = %v, want boom", err)
		}
	})
}

func TestTernMenuOffersWindowKinds(t *testing.T) {
	fakeTernRig(t)
	m := Model{}
	m.projectScopeLaunch = true
	m.rebuildClaudeMenuItems(nil)
	if len(m.claudeMenuItems) != 2 || m.claudeMenuItems[1].kind != "tmux" || m.claudeMenuItems[1].label != "Tern tab" {
		t.Fatalf("items = %+v", m.claudeMenuItems)
	}
	if got := llmItemHint("tmux"); got != "new Tern tab" {
		t.Fatalf("hint = %q", got)
	}
}
