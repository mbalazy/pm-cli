package mcpserver

import (
	"strings"
	"testing"

	"github.com/mbalazy/pm-cli/internal/service"
	"github.com/mbalazy/pm-cli/internal/storage"
)

// The plan end to end through the registered tools: add (text, task link,
// date), list for one project and for all, close, move, the overdue block,
// and the block pm_context carries.
func TestE2EPlan(t *testing.T) {
	store, _ := setupMCPTestStore(t)
	sess := startMCP(t, store)

	text, isErr := call(t, sess, "pm_plan_add", map[string]any{"project": "test", "text": "review the merge request", "when": "today", "refs": []string{"ACME-253"}})
	if isErr {
		t.Fatalf("add: %s", text)
	}
	var added service.PlanItemResult
	mustUnmarshal(t, text, &added)
	if added.Item.ID != "p1" || added.Item.Status != storage.PlanOpen || added.Project != "test" {
		t.Fatalf("add result: %+v", added)
	}

	// A task-linked item needs no text; an old week makes it overdue.
	if text, isErr = call(t, sess, "pm_plan_add", map[string]any{"project": "test", "task": "t-1", "when": "2020-W10"}); isErr {
		t.Fatalf("add with a task: %s", text)
	}
	if text, isErr = call(t, sess, "pm_plan_add", map[string]any{"project": "test", "text": "someday", "when": "later"}); isErr {
		t.Fatalf("add later: %s", text)
	}

	for name, args := range map[string]map[string]any{
		"no text, no task": {"project": "test", "when": "today"},
		"bad window":       {"project": "test", "text": "x", "when": "whenever"},
		"date on a week":   {"project": "test", "text": "demo", "kind": "date", "when": "week"},
		"unknown project":  {"project": "nope", "text": "x"},
	} {
		if out, isErr := call(t, sess, "pm_plan_add", args); !isErr {
			t.Errorf("%s: want a tool error, got %s", name, out)
		}
	}

	text, isErr = call(t, sess, "pm_plan_list", map[string]any{"project": "test"})
	if isErr {
		t.Fatalf("list: %s", text)
	}
	var list service.PlanListResult
	mustUnmarshal(t, text, &list)
	if len(list.Rows) != 1 || len(list.Overdue) != 1 || len(list.Later) != 1 || list.Counts.Today != 1 {
		t.Fatalf("list: rows=%d overdue=%d later=%d counts=%+v", len(list.Rows), len(list.Overdue), len(list.Later), list.Counts)
	}
	if list.Overdue[0].Title == "" || list.Overdue[0].Task != "t-1" || !strings.Contains(list.Note, "decision") {
		t.Errorf("the overdue row takes its title from the task, and the note asks for a decision: %+v / %q", list.Overdue[0], list.Note)
	}
	// No project = every project.
	if text, isErr = call(t, sess, "pm_plan_list", map[string]any{}); isErr || !strings.Contains(text, "review the merge request") {
		t.Errorf("all-projects list: %s", text)
	}

	// pm_context carries today's item and the counts.
	text, _ = call(t, sess, "pm_context", map[string]any{"project": "test"})
	if !strings.Contains(text, `"plan"`) || !strings.Contains(text, "review the merge request") {
		t.Errorf("pm_context has no plan block: %s", text)
	}

	// Move the overdue item to next week, close today's.
	text, isErr = call(t, sess, "pm_plan_update", map[string]any{"project": "test", "id": "p2", "when": "next"})
	if isErr {
		t.Fatalf("move: %s", text)
	}
	var moved service.PlanItemResult
	mustUnmarshal(t, text, &moved)
	if moved.Item.Moves != 1 {
		t.Errorf("a push to a later week is counted: %+v", moved.Item)
	}
	if text, isErr = call(t, sess, "pm_plan_update", map[string]any{"project": "test", "id": "p1", "status": "done"}); isErr {
		t.Fatalf("done: %s", text)
	}
	if out, isErr := call(t, sess, "pm_plan_update", map[string]any{"project": "test", "id": "p9", "status": "done"}); !isErr {
		t.Errorf("unknown item: want a tool error, got %s", out)
	}
	text, _ = call(t, sess, "pm_plan_list", map[string]any{"project": "test"})
	list = service.PlanListResult{}
	mustUnmarshal(t, text, &list)
	if len(list.Overdue) != 0 || list.Counts.Done != 1 || list.Counts.Today != 0 || len(list.Later) != 2 {
		t.Errorf("after move + done: overdue=%d later=%d counts=%+v", len(list.Overdue), len(list.Later), list.Counts)
	}
}
