package storage

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// SetSpec rewrites the Spec block and restarts the count of Log entries that
// came after it. It is the one mutation that claims "this reads as current
// truth now"; a writer that only appends a line INTO the Spec (run-epic's
// Manager Notes) uses ApplySpec and leaves the count alone.
func (t *Task) SetSpec(spec string) {
	t.Body = ApplySpec(t.Body, spec)
	t.Meta.SpecChanged = Now()
	t.Meta.LogSinceSpec = 0
}

// AppendLog adds one entry to the Log and counts it against the Spec. In a
// call that does both, append FIRST: the entry is then the pointer to the
// rewrite, not news that came after it.
func (t *Task) AppendLog(entry string) {
	body := strings.TrimRight(t.Body, "\n")
	if body == "" {
		t.Body = entry
	} else {
		t.Body = body + "\n\n" + entry
	}
	if ExtractSpec(t.Body) != "" {
		t.Meta.LogSinceSpec++
	}
}

// SpecStaleEntries is how many Log entries after the Spec make a reader
// worth warning. One or two are routine progress notes.
const SpecStaleEntries = 3

// SpecBehind says in one sentence that the Log moved on after the Spec, ""
// when it did not. On real stores the Spec was found EXCLUDING the very
// approach a later Log entry records as accepted (2026-12): a session that
// trusts it builds the wrong thing, and nothing in the file said so.
func (t *Task) SpecBehind() string {
	n := t.Meta.LogSinceSpec
	if n < SpecStaleEntries {
		return ""
	}
	if t.Meta.SpecChanged == "" {
		// The count began after this version first touched the task.
		return fmt.Sprintf("at least %d Log entries are newer than the Spec", n)
	}
	return fmt.Sprintf("%d Log entries are newer than the Spec (last rewritten %s)", n, StampDate(t.Meta.SpecChanged))
}

// LogKeep is how many runes of the newest Log an archiving leaves in the task.
const LogKeep = 4000

// LogArchivePath is the file a task's archived Log entries go to. A dot
// directory, like .timeline: GetTasks reads every *.md next to project.yaml
// as a task.
func LogArchivePath(projectDir, taskID string) string {
	return filepath.Join(projectDir, ".log-archive", taskID+".md")
}

// ArchiveLog moves the Log's older part out of the task into its archive
// file and leaves the newest ~LogKeep runes behind a one-line pointer.
// Nothing is deleted: replacedSpec, the Spec this same call rewrote ("" =
// none), goes into the archive too, because folding a long history into it
// is exactly when a detail gets dropped. It returns the runes moved, 0 when the Log is already
// that short. The task itself is NOT written: the caller does that next,
// and a failure between the two leaves the entries in both places, never in
// neither.
func ArchiveLog(t *Task, projectDir, replacedSpec string) (int, error) {
	if err := ValidateTaskID(t.Meta.ID); err != nil {
		return 0, err // the id becomes a file name
	}
	spec, log, _ := SplitSpecLog(t.Body)
	older, kept := splitOlderLog(log, LogKeep)
	if older == "" {
		return 0, nil
	}
	path := LogArchivePath(projectDir, t.Meta.ID)
	existing, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return 0, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return 0, err
	}
	n := len([]rune(older))
	if replacedSpec != "" && replacedSpec != ExtractSpec(t.Body) {
		older = fmt.Sprintf("[%s: the Spec as it read before it was rewritten]\n\n%s\n\n[%s: Log entries]\n\n%s", Today(), replacedSpec, Today(), older)
	}
	out := strings.TrimRight(string(existing), "\n")
	if out != "" {
		out += "\n\n"
	}
	if err := atomicWriteFile(path, []byte(out+older+"\n"), 0o644); err != nil {
		return 0, err
	}
	pointer := fmt.Sprintf("[%s: %d older Log characters moved to .log-archive/%s.md]", Today(), n, t.Meta.ID)
	parts := []string{}
	for _, p := range []string{spec, pointer, kept} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	t.Body = strings.Join(parts, "\n\n")
	return n, nil
}

// splitOlderLog cuts log so the second part is at most keep runes and starts
// at a paragraph, else at a line. older is "" when log already fits or has
// no such boundary.
func splitOlderLog(log string, keep int) (older, kept string) {
	r := []rune(log)
	if len(r) <= keep {
		return "", log
	}
	cut := len(string(r[:len(r)-keep]))
	for _, sep := range []string{"\n\n", "\n"} {
		// The separator may straddle the cut, hence the step back.
		from := max(0, cut-len(sep))
		if i := strings.Index(log[from:], sep); i >= 0 {
			at := from + i
			older, kept = strings.TrimSpace(log[:at]), strings.TrimSpace(log[at:])
			if older != "" && kept != "" {
				return older, kept
			}
		}
	}
	return "", log
}
