package mcpserver

import (
	"strings"
	"testing"

	"github.com/mbalazy/pm-cli/internal/service"
)

// pm_get_task's body views through the real handler: the default is the
// tail (Spec whole + newest Log), body=full is the old unbounded read,
// body=spec drops the Log, an unknown view is a tool error.
func TestGetTaskBodyViewsE2E(t *testing.T) {
	store, _ := setupMCPTestStore(t)
	sess := startMCP(t, store)
	logText := strings.Repeat("an older Log line that nobody needs at session start\n", 200)
	var added struct {
		ID string `json:"id"`
	}
	mustUnmarshal(t, mustCall(t, sess, "pm_add_task", map[string]any{
		"project": "test", "title": "Long log", "spec": "current truth", "body": logText + "newest entry",
	}), &added)

	type view struct {
		Body        string `json:"body"`
		BodyOmitted int    `json:"body_omitted"`
		Title       string `json:"title"`
	}
	get := func(args map[string]any) view {
		t.Helper()
		args["project"], args["task_id"] = "test", added.ID
		var v view
		mustUnmarshal(t, mustCall(t, sess, "pm_get_task", args), &v)
		return v
	}

	def := get(map[string]any{})
	if !strings.Contains(def.Body, "current truth") || !strings.HasSuffix(def.Body, "newest entry") {
		t.Fatalf("default view must keep the Spec and the newest entry: %q", def.Body[:80])
	}
	if def.BodyOmitted == 0 || len([]rune(def.Body)) > service.GetTaskLogTail+300 || def.Title != "Long log" {
		t.Fatalf("default view not cut: omitted %d, len %d", def.BodyOmitted, len(def.Body))
	}

	full := get(map[string]any{"body": "full"})
	if full.BodyOmitted != 0 || !strings.Contains(full.Body, logText) {
		t.Fatalf("full view must be the whole body: omitted %d", full.BodyOmitted)
	}

	spec := get(map[string]any{"body": "spec"})
	if !strings.Contains(spec.Body, "current truth") || strings.Contains(spec.Body, "newest entry") {
		t.Fatalf("spec view: %q", spec.Body)
	}

	text, isErr := call(t, sess, "pm_get_task", map[string]any{"project": "test", "task_id": added.ID, "body": "head"})
	if !isErr || !strings.Contains(text, `invalid body "head"`) {
		t.Fatalf("unknown view must be a tool error, got %v %s", isErr, text)
	}
}
