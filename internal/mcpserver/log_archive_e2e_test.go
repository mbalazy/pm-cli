package mcpserver

import (
	"os"
	"strings"
	"testing"

	"github.com/mbalazy/pm-cli/internal/storage"
)

// The whole upkeep loop over the real handlers: the receipt asks, a read
// warns, archive_log without a spec is refused, with one it shortens.
func TestE2ESpecFreshnessAndArchiveLog(t *testing.T) {
	store, _ := setupMCPTestStore(t)
	sess := startMCP(t, store)
	update := func(args map[string]any) (string, bool) {
		args["project"], args["task_id"] = "test", "t-1"
		return call(t, sess, "pm_update_task", args)
	}
	type view struct {
		SpecNote     string `json:"spec_note"`
		LogSinceSpec int    `json:"log_since_spec"`
		LogArchive   string `json:"log_archive"`
		LogChars     int    `json:"log_chars"`
		Note         string `json:"note"`
		Body         string `json:"body"`
	}
	get := func() (v view) {
		text, _ := call(t, sess, "pm_get_task", map[string]any{"project": "test", "task_id": "t-1"})
		mustUnmarshal(t, text, &v)
		return v
	}

	update(map[string]any{"spec": "EXCLUDED: plan B"})
	if v := get(); v.SpecNote != "" || v.LogArchive != "" {
		t.Fatalf("a fresh Spec carries no warning: %+v", v)
	}
	var last view
	for i := 0; i < 8; i++ {
		text, isErr := update(map[string]any{"body_append": strings.Repeat("n", 2500)})
		if isErr {
			t.Fatal(text)
		}
		last = view{}
		mustUnmarshal(t, text, &last)
	}
	if !strings.Contains(last.Note, "8 Log entries") || !strings.Contains(last.Note, "archive_log") {
		t.Errorf("receipt note = %q, want both upkeep asks", last.Note)
	}
	if v := get(); v.LogSinceSpec != 8 || !strings.Contains(v.SpecNote, "newest entry wins") {
		t.Errorf("read must warn: %+v", v.SpecNote)
	}

	before, _ := store.FindTask("test", "t-1")
	text, isErr := update(map[string]any{"archive_log": true, "body_append": "must not land"})
	if !isErr || !strings.Contains(text, "needs spec") {
		t.Fatalf("archive_log alone must be refused, got %s", text)
	}
	if after, _ := store.FindTask("test", "t-1"); after.Body != before.Body {
		t.Error("a refused call writes nothing")
	}

	text, isErr = update(map[string]any{"archive_log": true, "spec": "Plan B accepted", "body_append": "decision -> see Spec"})
	if isErr {
		t.Fatal(text)
	}
	last = view{}
	mustUnmarshal(t, text, &last)
	if last.LogChars > storage.LogKeep+200 || last.Note != "" {
		t.Errorf("after archiving: %d chars, note %q", last.LogChars, last.Note)
	}
	v := get()
	if v.SpecNote != "" || !strings.Contains(v.Body, "Plan B accepted") || !strings.Contains(v.Body, "decision -> see Spec") {
		t.Errorf("after the rewrite: %+v", v)
	}
	if data, err := os.ReadFile(v.LogArchive); err != nil || !strings.Contains(string(data), strings.Repeat("n", 2500)) {
		t.Errorf("log_archive %q must hold the old entries: %v", v.LogArchive, err)
	} else if !strings.Contains(string(data), "EXCLUDED: plan B") {
		t.Error("the replaced Spec must survive in the archive")
	}
}
