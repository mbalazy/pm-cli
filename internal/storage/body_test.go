package storage

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestSpecBehindCountsEntriesAfterTheSpec(t *testing.T) {
	task := &Task{}
	task.AppendLog("before any spec")
	if task.Meta.LogSinceSpec != 0 {
		t.Fatalf("no Spec, nothing to be behind: %d", task.Meta.LogSinceSpec)
	}
	task.SetSpec("Spec v1")
	if task.Meta.SpecChanged == "" {
		t.Fatal("SetSpec must stamp spec_changed")
	}
	for i := 1; i <= SpecStaleEntries; i++ {
		if got := task.SpecBehind(); got != "" {
			t.Fatalf("after %d entries: %q, want no warning yet", i-1, got)
		}
		task.AppendLog(fmt.Sprintf("entry %d", i))
	}
	if got := task.SpecBehind(); !strings.Contains(got, "3 Log entries") || !strings.Contains(got, Today()) {
		t.Fatalf("SpecBehind = %q", got)
	}
	// The canonical call: a pointer line plus the rewrite.
	task.AppendLog("Q3 resolved -> see Spec")
	task.SetSpec("Spec v2")
	if task.Meta.LogSinceSpec != 0 || task.SpecBehind() != "" {
		t.Fatalf("a rewrite restarts the count: %d", task.Meta.LogSinceSpec)
	}

	// A task from before the field: the count is only a lower bound.
	old := &Task{Body: ApplySpec("", "old spec")}
	for i := 0; i < SpecStaleEntries; i++ {
		old.AppendLog("x")
	}
	if got := old.SpecBehind(); !strings.HasPrefix(got, "at least 3") {
		t.Fatalf("unknown spec age: %q", got)
	}
}

func TestArchiveLogLosesNothing(t *testing.T) {
	dir := t.TempDir()
	task := &Task{Meta: TaskMeta{ID: "acme-1"}}
	task.SetSpec("the truth")
	entry := func(i int) string {
		return fmt.Sprintf("2026-12-%02d: wpis łąka %d %s", i, i, strings.Repeat("z", 400))
	}
	for i := 1; i <= 25; i++ {
		task.AppendLog(entry(i))
	}
	n, err := ArchiveLog(task, dir, "")
	if err != nil || n == 0 {
		t.Fatalf("archive: %d, %v", n, err)
	}
	first, _ := os.ReadFile(LogArchivePath(dir, "acme-1"))
	_, log, ok := SplitSpecLog(task.Body)
	if !ok || ExtractSpec(task.Body) != "the truth" {
		t.Fatalf("the Spec must survive untouched: %q", task.Body[:80])
	}
	if l := len([]rune(log)); l > LogKeep+200 {
		t.Errorf("kept Log = %d runes", l)
	}
	if !strings.Contains(log, ".log-archive/acme-1.md") {
		t.Errorf("no pointer to the archive in %q", log[:120])
	}
	for i := 1; i <= 25; i++ {
		if a, k := strings.Contains(string(first), entry(i)), strings.Contains(log, entry(i)); a == k {
			t.Errorf("entry %d: archived=%v kept=%v, want it whole in exactly one place", i, a, k)
		}
	}

	// Short now: a second call moves nothing.
	if n, err := ArchiveLog(task, dir, ""); err != nil || n != 0 {
		t.Errorf("second archive: %d, %v", n, err)
	}
	// A later round appends to the same file.
	for i := 26; i <= 45; i++ {
		task.AppendLog(entry(i))
	}
	if n, err := ArchiveLog(task, dir, ""); err != nil || n == 0 {
		t.Fatalf("third archive: %d, %v", n, err)
	}
	second, _ := os.ReadFile(LogArchivePath(dir, "acme-1"))
	if !strings.HasPrefix(string(second), strings.TrimRight(string(first), "\n")) {
		t.Error("an earlier archive must never be rewritten")
	}
	for i := 1; i <= 45; i++ {
		if strings.Count(string(second)+task.Body, entry(i)) != 1 {
			t.Errorf("entry %d must exist exactly once", i)
		}
	}
}

func TestArchiveLogRefusesAnUnsafeID(t *testing.T) {
	task := &Task{Meta: TaskMeta{ID: "../x"}, Body: strings.Repeat("a line\n\n", 2000)}
	if _, err := ArchiveLog(task, t.TempDir(), ""); err == nil {
		t.Fatal("the id becomes a file name and must be validated")
	}
}

func TestSplitOlderLogWithoutABoundary(t *testing.T) {
	log := strings.Repeat("a", 9000)
	if older, kept := splitOlderLog(log, 4000); older != "" || kept != log {
		t.Errorf("one long line is never cut in half")
	}
}

func TestDeleteTaskRemovesItsLogArchive(t *testing.T) {
	store, task := setupArchiveTask(t)
	path := LogArchivePath(store.ProjectDir(task.Project), task.Meta.ID)
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteTask(task); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the freed id would hand this archive to the next task: %v", err)
	}
}

func setupArchiveTask(t *testing.T) (*Store, *Task) {
	t.Helper()
	store := &Store{Root: t.TempDir()}
	if err := store.CreateProject("acme", &Project{Name: "acme"}); err != nil {
		t.Fatal(err)
	}
	task := NewTask("acme-1", "long one", "acme")
	task.SetSpec("truth")
	for i := 0; i < 20; i++ {
		task.AppendLog(strings.Repeat("e", 500))
	}
	if err := store.AddTask("acme", task); err != nil {
		t.Fatal(err)
	}
	if n, err := ArchiveLog(task, store.ProjectDir("acme"), ""); err != nil || n == 0 {
		t.Fatalf("archive: %d, %v", n, err)
	}
	if err := WriteTask(task); err != nil {
		t.Fatal(err)
	}
	return store, task
}
