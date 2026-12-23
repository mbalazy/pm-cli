package board

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// The launches that open "a window beside the board" need a terminal
// multiplexer that can be told to open one. tmux was the only one; Tern (a
// terminal with its own sessions and tabs, driven by the `tern` CLI) is the
// second. The menu kinds keep their "-tmux" names: they are identifiers the
// overlay, the key table and the tests share, and mean "in a new window".
const (
	muxNone = ""
	muxTmux = "tmux"
	muxTern = "tern"
)

// muxKind names the multiplexer the board runs under. tmux wins when both are
// set: a tmux started inside a Tern pane inherits TERN_PANE, and there the
// window the user is looking at is tmux's.
func muxKind() string {
	if os.Getenv("TMUX") != "" {
		return muxTmux
	}
	if os.Getenv("TERN_PANE") != "" && ternExe() != "" {
		return muxTern
	}
	return muxNone
}

// ternExe is the Tern binary. Tern exports TERN_EXE into every pane because
// the app bundle is not on PATH by default.
func ternExe() string {
	if exe := os.Getenv("TERN_EXE"); exe != "" {
		return exe
	}
	if exe, err := exec.LookPath("tern"); err == nil {
		return exe
	}
	return ""
}

// muxName is the multiplexer's name in a toast ("Launched in tmux").
func muxName() string {
	if muxKind() == muxTern {
		return "Tern"
	}
	return "tmux"
}

// muxWindowLabel is the menu's name for the new-window variant.
func muxWindowLabel() string {
	if muxKind() == muxTern {
		return "Tern tab"
	}
	return "tmux window"
}

// muxNewWindow opens a window (tmux) or a tab (Tern) named name that runs
// shellCmd via sh -c, and returns the session it landed in.
func muxNewWindow(name, shellCmd string) (string, error) {
	if muxKind() == muxTern {
		return ternNewTab(name, shellCmd)
	}
	return tmuxNewWindow(name, shellCmd)
}

type ternListing struct {
	Sessions []struct {
		Name string `json:"name"`
		Tabs []struct {
			Blocks []struct {
				ID json.Number `json:"id"`
			} `json:"blocks"`
		} `json:"tabs"`
	} `json:"sessions"`
}

// ternSessionOfPane returns the name of the session holding the board's own
// pane. Without it `tern new tab` opens the tab in the session the window
// shows, which is another one as soon as the user has switched away.
func ternSessionOfPane(exe string) string {
	pane := os.Getenv("TERN_PANE")
	out, err := exec.Command(exe, "ls", "--json").Output()
	if err != nil || pane == "" {
		return ""
	}
	var ls ternListing
	if json.Unmarshal(out, &ls) != nil {
		return ""
	}
	for _, s := range ls.Sessions {
		for _, t := range s.Tabs {
			for _, b := range t.Blocks {
				if b.ID.String() == pane {
					return s.Name
				}
			}
		}
	}
	return ""
}

// ternNewTab opens a Tern tab running shellCmd via sh -c and names it. The
// tab closes when the command succeeds, as a tmux window does; the launches
// that must stay readable end in a pause of their own. A failed rename is not
// an error: the tab then carries its program's name.
func ternNewTab(name, shellCmd string) (string, error) {
	exe := ternExe()
	sess := ternSessionOfPane(exe)
	args := []string{"new", "tab"}
	if sess != "" {
		args = append(args, sess)
	}
	args = append(args, "--json", "--", "sh", "-c", shellCmd)
	out, err := exec.Command(exe, args...).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return sess, fmt.Errorf("%s", msg)
	}
	if id := ternBlockID(out); id != "" && name != "" {
		exec.Command(exe, "rename", id, name).Run()
	}
	return sess, nil
}

// ternBlockID reads the new block's id out of `tern new tab --json`.
func ternBlockID(out []byte) string {
	var made struct {
		Block json.Number `json:"block"`
	}
	if json.Unmarshal(out, &made) != nil {
		return ""
	}
	return made.Block.String()
}
