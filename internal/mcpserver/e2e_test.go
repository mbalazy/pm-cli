package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mbalazy/pm-cli/internal/storage"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// startMCP wires the REAL registered tool handlers to an in-memory MCP
// client session, so tests exercise the exact code Claude Code calls
// (input decoding, handler logic, JSON rendering) - not a re-simulation.
func startMCP(t *testing.T, store storage.TaskStore) *mcp.ClientSession {
	t.Helper()
	s := mcp.NewServer(&mcp.Implementation{Name: "pm-test", Version: "test"}, nil)
	registerTools(s, store)

	serverT, clientT := mcp.NewInMemoryTransports()
	ctx := context.Background()
	go func() { _ = s.Run(ctx, serverT) }()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "test"}, nil)
	sess, err := client.Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = sess.Close() })
	return sess
}

// call invokes a tool and returns (text payload, isError).
func call(t *testing.T, sess *mcp.ClientSession, tool string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := sess.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("call %s: %v", tool, err)
	}
	var sb strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			sb.WriteString(tc.Text)
		}
	}
	return sb.String(), res.IsError
}

func mustUnmarshal(t *testing.T, text string, v any) {
	t.Helper()
	if err := json.Unmarshal([]byte(text), v); err != nil {
		t.Fatalf("unmarshal %q: %v", text, err)
	}
}

func TestE2EAddGetUpdateMoveDelete(t *testing.T) {
	store, _ := setupMCPTestStore(t)
	sess := startMCP(t, store)

	// add with spec + brief + links
	text, isErr := call(t, sess, "pm_add_task", map[string]any{
		"project": "test", "title": "New feature",
		"spec":  "## Description\nBuild X",
		"brief": "cold start ctx",
		"links": map[string]string{"jira": "SCRUM-9"},
		"tags":  []string{"feat"},
	})
	if isErr {
		t.Fatalf("add_task error: %s", text)
	}
	var added struct {
		ID        string `json:"id"`
		SpecChars int    `json:"spec_chars"`
	}
	mustUnmarshal(t, text, &added)
	if added.ID == "" || added.SpecChars == 0 {
		t.Fatalf("add result: %+v", added)
	}
	if strings.Contains(text, "Build X") || strings.Contains(text, "cold start ctx") {
		t.Errorf("add answers a receipt, never the text it was sent: %s", text)
	}

	// get
	text, isErr = call(t, sess, "pm_get_task", map[string]any{"project": "test", "task_id": added.ID})
	if isErr {
		t.Fatalf("get_task error: %s", text)
	}

	// update: merge a link, append body, overwrite brief
	text, isErr = call(t, sess, "pm_update_task", map[string]any{
		"project": "test", "task_id": added.ID,
		"links":       map[string]string{"pr": "https://x/pr/1"},
		"body_append": "Session 1: note",
		"brief":       "new brief",
	})
	if isErr {
		t.Fatalf("update_task error: %s", text)
	}
	if strings.Contains(text, "Session 1: note") || strings.Contains(text, "Build X") || strings.Contains(text, "new brief") {
		t.Errorf("update answers a receipt, never the task's text: %s", text)
	}
	final, err := store.FindTask("test", added.ID)
	if err != nil {
		t.Fatal(err)
	}
	if final.Meta.Links["jira"] != "SCRUM-9" || final.Meta.Links["pr"] != "https://x/pr/1" {
		t.Fatalf("links must merge, got %v", final.Meta.Links)
	}
	if !strings.Contains(final.Body, "Build X") || !strings.Contains(final.Body, "Session 1: note") {
		t.Fatalf("body: %q", final.Body)
	}
	if final.Meta.Brief != "new brief" {
		t.Fatalf("brief: %q", final.Meta.Brief)
	}

	// move to done
	_, isErr = call(t, sess, "pm_move_task", map[string]any{"project": "test", "task_id": added.ID, "new_status": "done"})
	if isErr {
		t.Fatal("move_task error")
	}
	moved, _ := store.FindTask("test", added.ID)
	if moved.Meta.Status != storage.StatusDone {
		t.Fatalf("status = %s", moved.Meta.Status)
	}

	// delete: a fuzzy/title query must NOT delete anything
	text, isErr = call(t, sess, "pm_delete_task", map[string]any{"project": "test", "task_id": "New feature"})
	if !isErr {
		t.Fatalf("delete_task with fuzzy title query should error, got: %s", text)
	}
	if _, err := store.FindTask("test", added.ID); err != nil {
		t.Fatalf("task must survive a fuzzy delete query, got: %v", err)
	}

	// delete: exact ID removes the task
	_, isErr = call(t, sess, "pm_delete_task", map[string]any{"project": "test", "task_id": added.ID})
	if isErr {
		t.Fatal("delete_task error")
	}
	if _, err := store.FindTask("test", added.ID); err == nil {
		t.Fatal("task still exists after delete")
	}
}

// TestE2EUpdateProject: the handler patches only the fields it was given and
// leaves the rest of project.yaml as it found it, links merging instead of
// replacing. (It cannot exercise the mid-handler race the lock exists for -
// the parallel write below is sequenced BEFORE the call; the serialization
// itself is covered by storage's TestMutateProjectSerializesLostUpdate.)
func TestE2EUpdateProject(t *testing.T) {
	store, _ := setupMCPTestStore(t)
	sess := startMCP(t, store)

	// A parallel writer sets fields this call will not touch.
	proj, err := store.GetProject("test")
	if err != nil {
		t.Fatal(err)
	}
	proj.Repo = "git@x:test.git"
	proj.Links = map[string]string{"board": "https://x/board"}
	if err := store.UpdateProject("test", proj); err != nil {
		t.Fatal(err)
	}

	text, isErr := call(t, sess, "pm_update_project", map[string]any{
		"project": "test",
		"stack":   "Go, Bubble Tea",
		"links":   map[string]string{"ci": "https://x/ci"},
	})
	if isErr {
		t.Fatalf("update_project error: %s", text)
	}

	final, err := store.GetProject("test")
	if err != nil {
		t.Fatal(err)
	}
	if final.Stack != "Go, Bubble Tea" {
		t.Fatalf("stack not applied: %q", final.Stack)
	}
	if final.Name != "Test Project" || final.Path != "/home/user/test" || final.Repo != "git@x:test.git" {
		t.Fatalf("untouched fields clobbered: %+v", final)
	}
	if final.Links["board"] != "https://x/board" || final.Links["ci"] != "https://x/ci" {
		t.Fatalf("links must merge, got %v", final.Links)
	}

	// The slack mapping's channels are optional in the SCHEMA: a workspace
	// alone passes, and the documented empty mapping removes the key. Both
	// used to fail the SDK's validation before the handler ran.
	if text, isErr := call(t, sess, "pm_update_project", map[string]any{
		"project": "test", "slack": map[string]any{"workspace": "orbit"},
	}); isErr {
		t.Fatalf("slack without channels: %s", text)
	}
	if p, _ := store.GetProject("test"); p.Slack == nil || p.Slack.Workspace != "orbit" {
		t.Fatalf("slack workspace not applied: %+v", p.Slack)
	}
	if text, isErr := call(t, sess, "pm_update_project", map[string]any{
		"project": "test", "slack": map[string]any{},
	}); isErr {
		t.Fatalf("empty slack mapping: %s", text)
	}
	if p, _ := store.GetProject("test"); p.Slack != nil {
		t.Fatalf("an empty mapping must remove the key, got %+v", p.Slack)
	}
}

// TestE2EUpdateProjectArchived drives the real pm_update_project handler for
// the archived flag (previously only exercised via storage.WriteProject
// directly, bypassing the handler) and confirms it flows into
// ListActiveProjects like everywhere else that reads it.
func TestE2EUpdateProjectArchived(t *testing.T) {
	store, _ := setupMCPTestStore(t)
	sess := startMCP(t, store)

	if _, isErr := call(t, sess, "pm_update_project", map[string]any{
		"project": "test", "archived": true,
	}); isErr {
		t.Fatal("update_project error")
	}
	proj, err := store.GetProject("test")
	if err != nil {
		t.Fatal(err)
	}
	if !proj.Archived {
		t.Fatal("archived not set")
	}
	active, err := store.ListActiveProjects()
	if err != nil {
		t.Fatal(err)
	}
	for _, slug := range active {
		if slug == "test" {
			t.Fatal("archived project must not appear in ListActiveProjects")
		}
	}

	if _, isErr := call(t, sess, "pm_update_project", map[string]any{
		"project": "test", "archived": false,
	}); isErr {
		t.Fatal("update_project error")
	}
	proj, err = store.GetProject("test")
	if err != nil {
		t.Fatal(err)
	}
	if proj.Archived {
		t.Fatal("archived not cleared")
	}
}

func TestE2EErrorsAreToolErrors(t *testing.T) {
	store, _ := setupMCPTestStore(t)
	sess := startMCP(t, store)

	text, isErr := call(t, sess, "pm_get_task", map[string]any{"project": "test", "task_id": "t-404"})
	if !isErr {
		t.Fatalf("missing task must be a tool error, got: %s", text)
	}
	text, isErr = call(t, sess, "pm_update_task", map[string]any{"project": "nope", "task_id": "t-1"})
	if !isErr {
		t.Fatalf("unknown project must be a tool error, got: %s", text)
	}
}

// TestE2EInvalidStatusRejected: a status outside the project's set renders on
// no board column (the task vanishes), so both mutation paths must reject it -
// while system-level "archived" always passes.
func TestE2EInvalidStatusRejected(t *testing.T) {
	store, _ := setupMCPTestStore(t)
	sess := startMCP(t, store)

	text, isErr := call(t, sess, "pm_move_task", map[string]any{"project": "test", "task_id": "t-1", "new_status": "dnoe"})
	if !isErr {
		t.Fatalf("pm_move_task with a typo'd status must be a tool error, got: %s", text)
	}
	text, isErr = call(t, sess, "pm_update_task", map[string]any{"project": "test", "task_id": "t-1", "status": "bogus"})
	if !isErr {
		t.Fatalf("pm_update_task with an unknown status must be a tool error, got: %s", text)
	}
	after, err := store.FindTask("test", "t-1")
	if err != nil {
		t.Fatal(err)
	}
	if after.Meta.Status != storage.StatusDoing {
		t.Fatalf("rejected writes must not change the status, got %s", after.Meta.Status)
	}

	if text, isErr = call(t, sess, "pm_move_task", map[string]any{"project": "test", "task_id": "t-1", "new_status": "archived"}); isErr {
		t.Fatalf("archived must always be movable to: %s", text)
	}
}

// TestE2EAddTaskRejectsTraversingID: pm_add_task's `id` param is raw input
// that becomes the leading component of the task's file name, exactly like the
// CLI's --id - so the traversal hole was never CLI-only. The guard lives in
// Store.AddTask (storage.ValidateTaskID), which is why driving the real
// handler end to end is the test that proves BOTH entry paths are covered.
func TestE2EAddTaskRejectsTraversingID(t *testing.T) {
	store, _ := setupMCPTestStore(t)
	sess := startMCP(t, store)
	root := store.RootDir()

	before, err := store.GetTasks("test")
	if err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{"../escaped", "../../escaped", "sub/dir-1"} {
		text, isErr := call(t, sess, "pm_add_task", map[string]any{
			"project": "test", "title": "Escaping task", "id": id,
		})
		if !isErr {
			t.Fatalf("id %q must be a tool error, got: %s", id, text)
		}
		// Pin the message to ValidateTaskID's own wording: a looser assertion
		// would still pass if the validator were dropped and the call failed
		// for some other reason (e.g. an SDK-level decode error).
		if !strings.Contains(text, "invalid task id") {
			t.Errorf("id %q: error must come from ValidateTaskID, got: %s", id, text)
		}
	}

	after, err := store.GetTasks("test")
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Fatalf("rejected adds created tasks (%d -> %d)", len(before), len(after))
	}
	// And nothing landed outside the project dir - in the pm root or above it.
	for _, dir := range []string{root, filepath.Dir(root)} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if strings.Contains(e.Name(), "escap") {
				t.Fatalf("task file escaped to %s", filepath.Join(dir, e.Name()))
			}
		}
	}

	// A legit ID still round-trips - this is hardening, not a schema change.
	if text, isErr := call(t, sess, "pm_add_task", map[string]any{
		"project": "test", "title": "Explicit id", "id": "t-99",
	}); isErr {
		t.Fatalf("valid explicit id rejected: %s", text)
	}
	if _, err := store.FindTaskExact("test", "t-99"); err != nil {
		t.Fatalf("valid explicit id not created: %v", err)
	}
}

// TestE2EUnsafePrefixRejected: `prefix` is the ID source for every auto-minted
// task ("<prefix>-<n>"), and AddTask validates the result - so accepting an
// unsafe prefix here would hand back a project that looks fine and then
// refuses every pm_add_task on it, blaming an ID nobody typed. Both write
// points must refuse it, and a rejected update must leave the project alone.
func TestE2EUnsafePrefixRejected(t *testing.T) {
	store, _ := setupMCPTestStore(t)
	sess := startMCP(t, store)

	text, isErr := call(t, sess, "pm_create_project", map[string]any{"slug": "acme", "prefix": "Acme Corp"})
	if !isErr {
		t.Fatalf("unsafe prefix on create must be a tool error, got: %s", text)
	}
	if !strings.Contains(text, "invalid prefix") {
		t.Errorf("error must come from ValidateProjectPrefix, got: %s", text)
	}
	if _, err := store.GetProject("acme"); err == nil {
		t.Fatal("rejected create still made the project")
	}

	text, isErr = call(t, sess, "pm_update_project", map[string]any{"project": "test", "prefix": "My Proj"})
	if !isErr {
		t.Fatalf("unsafe prefix on update must be a tool error, got: %s", text)
	}
	proj, err := store.GetProject("test")
	if err != nil {
		t.Fatal(err)
	}
	if proj.Prefix != "t" {
		t.Fatalf("rejected update changed the prefix to %q", proj.Prefix)
	}

	// The project still mints and accepts task ids, i.e. no lockout.
	if text, isErr := call(t, sess, "pm_add_task", map[string]any{"project": "test", "title": "Still works"}); isErr {
		t.Fatalf("add after the rejected prefix update failed: %s", text)
	}
}

func TestE2EContextAndListTasks(t *testing.T) {
	store, _ := setupMCPTestStore(t)
	sess := startMCP(t, store)

	text, isErr := call(t, sess, "pm_context", map[string]any{"project": "test"})
	if isErr {
		t.Fatalf("pm_context error: %s", text)
	}
	if !strings.Contains(text, "t-1") || !strings.Contains(text, "initial brief") {
		t.Fatalf("context must include the doing task + brief: %s", text)
	}

	text, isErr = call(t, sess, "pm_list_tasks", map[string]any{"project": "test", "status": "doing"})
	if isErr {
		t.Fatalf("list_tasks error: %s", text)
	}
	if !strings.Contains(text, "t-1") {
		t.Fatalf("list must include t-1: %s", text)
	}
}

// TestE2EConcurrentUpdatesDontDropWrites drives the REAL handler path from
// many goroutines: every body_append must survive (guarded by LockProject).
func TestE2EConcurrentUpdatesDontDropWrites(t *testing.T) {
	store, _ := setupMCPTestStore(t)
	sess := startMCP(t, store)

	const writers = 6
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, isErr := call(t, sess, "pm_update_task", map[string]any{
				"project": "test", "task_id": "t-1",
				"body_append": "entry-" + string(rune('A'+i)),
			})
			if isErr {
				t.Error("update error")
			}
		}(i)
	}
	wg.Wait()

	final, err := store.FindTask("test", "t-1")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < writers; i++ {
		want := "entry-" + string(rune('A'+i))
		if !strings.Contains(final.Body, want) {
			t.Fatalf("lost update: %s missing from body %q", want, final.Body)
		}
	}
}

// TestE2EListTasksBudget covers the pm_list_tasks output budget: default cap
// of 50 newest tasks, explicit total/shown + note on truncation, a working
// limit param, and one-line briefs in listings.
func TestE2EListTasksBudget(t *testing.T) {
	store, _ := setupMCPTestStore(t)
	projDir := filepath.Join(store.RootDir(), "test")
	for i := 2; i <= 60; i++ {
		storage.WriteTask(&storage.Task{
			Meta: storage.TaskMeta{
				ID:      fmt.Sprintf("t-%d", i),
				Title:   fmt.Sprintf("Task %d", i),
				Status:  storage.StatusTodo,
				Created: "2025-01-01",
				// Unique, lexicographically increasing "dates": Updated is
				// compared as a plain string, and t-60 must be the newest.
				Updated: fmt.Sprintf("2025-03-01-%03d", i),
				Brief:   "line one\nline two",
			},
			FilePath: filepath.Join(projDir, fmt.Sprintf("t-%d.md", i)),
			Project:  "test",
		})
	}
	sess := startMCP(t, store)

	type listOut struct {
		Tasks []struct {
			ID    string `json:"id"`
			Brief string `json:"brief"`
		} `json:"tasks"`
		Total int    `json:"total"`
		Shown int    `json:"shown"`
		Note  string `json:"note"`
	}

	t.Run("default limit truncates with note", func(t *testing.T) {
		text, isErr := call(t, sess, "pm_list_tasks", map[string]any{"project": "test"})
		if isErr {
			t.Fatalf("list error: %s", text)
		}
		var out listOut
		mustUnmarshal(t, text, &out)
		if out.Total != 60 || out.Shown != 50 || len(out.Tasks) != 50 {
			t.Fatalf("total=%d shown=%d len=%d, want 60/50/50", out.Total, out.Shown, len(out.Tasks))
		}
		if !strings.Contains(out.Note, "50 of 60") {
			t.Fatalf("note should report truncation, got %q", out.Note)
		}
	})

	t.Run("briefs are one line", func(t *testing.T) {
		text, _ := call(t, sess, "pm_list_tasks", map[string]any{"project": "test"})
		var out listOut
		mustUnmarshal(t, text, &out)
		for _, task := range out.Tasks {
			if strings.Contains(task.Brief, "\n") {
				t.Fatalf("brief of %s not one-line: %q", task.ID, task.Brief)
			}
			if task.Brief == "line one\nline two" {
				t.Fatalf("brief of %s not compressed", task.ID)
			}
		}
	})

	t.Run("limit param wins over default", func(t *testing.T) {
		text, _ := call(t, sess, "pm_list_tasks", map[string]any{"project": "test", "limit": 5})
		var out listOut
		mustUnmarshal(t, text, &out)
		if out.Shown != 5 || out.Total != 60 {
			t.Fatalf("shown=%d total=%d, want 5/60", out.Shown, out.Total)
		}
	})

	t.Run("limit above total shows everything without note", func(t *testing.T) {
		text, _ := call(t, sess, "pm_list_tasks", map[string]any{"project": "test", "limit": 100})
		var out listOut
		mustUnmarshal(t, text, &out)
		if out.Shown != 60 || out.Note != "" {
			t.Fatalf("shown=%d note=%q, want 60 and empty note", out.Shown, out.Note)
		}
	})

	t.Run("newest first survives truncation", func(t *testing.T) {
		text, _ := call(t, sess, "pm_list_tasks", map[string]any{"project": "test", "limit": 1})
		var out listOut
		mustUnmarshal(t, text, &out)
		if len(out.Tasks) != 1 || out.Tasks[0].ID != "t-60" {
			t.Fatalf("tasks[0]=%v, want the newest (t-60)", out.Tasks)
		}
	})

	// A limit far above the hard cap must never bypass it. 60 seeded tasks
	// stays well under the 200 cap, so this proves the clamp is disclosed even
	// when it never actually truncates the result; TestE2EListTasksHardCapTruncates
	// covers the case where the cap actually cuts the result down.
	t.Run("limit above hard cap is clamped and disclosed even without truncation", func(t *testing.T) {
		text, _ := call(t, sess, "pm_list_tasks", map[string]any{"project": "test", "limit": 10000})
		var out listOut
		mustUnmarshal(t, text, &out)
		if out.Shown != 60 || out.Total != 60 {
			t.Fatalf("shown=%d total=%d, want 60/60 (all seeded tasks, well under the cap)", out.Shown, out.Total)
		}
		if len(out.Tasks) > maxListLimit {
			t.Fatalf("returned %d tasks, must never exceed maxListLimit=%d", len(out.Tasks), maxListLimit)
		}
		if !strings.Contains(out.Note, fmt.Sprintf("capped at %d", maxListLimit)) {
			t.Fatalf("note should disclose the cap, got %q", out.Note)
		}
	})

	// limit == maxListLimit exactly is a request AT the ceiling, not above it -
	// it must not be reported as capped.
	t.Run("limit at the cap boundary is not reported as capped", func(t *testing.T) {
		text, _ := call(t, sess, "pm_list_tasks", map[string]any{"project": "test", "limit": maxListLimit})
		var out listOut
		mustUnmarshal(t, text, &out)
		if out.Shown != 60 || out.Note != "" {
			t.Fatalf("shown=%d note=%q, want 60 and empty note (limit==cap is not a clamp)", out.Shown, out.Note)
		}
	})
}

// TestE2EListTasksHardCapTruncates: no limit value can make pm_list_tasks
// return more than maxListLimit. Seeds more tasks than the cap so the clamp
// actually has to cut the result down, not just clamp an already-small one.
func TestE2EListTasksHardCapTruncates(t *testing.T) {
	store, _ := setupMCPTestStore(t)
	projDir := filepath.Join(store.RootDir(), "test")
	const seeded = maxListLimit + 5
	for i := 2; i <= seeded; i++ {
		storage.WriteTask(&storage.Task{
			Meta: storage.TaskMeta{
				ID:      fmt.Sprintf("t-%d", i),
				Title:   fmt.Sprintf("Task %d", i),
				Status:  storage.StatusTodo,
				Created: "2025-01-01",
				Updated: fmt.Sprintf("2025-03-01-%04d", i),
			},
			FilePath: filepath.Join(projDir, fmt.Sprintf("t-%d.md", i)),
			Project:  "test",
		})
	}
	sess := startMCP(t, store)

	text, isErr := call(t, sess, "pm_list_tasks", map[string]any{"project": "test", "limit": 10000})
	if isErr {
		t.Fatalf("list error: %s", text)
	}
	var out struct {
		Tasks []struct{ ID string } `json:"tasks"`
		Total int                   `json:"total"`
		Shown int                   `json:"shown"`
		Note  string                `json:"note"`
	}
	mustUnmarshal(t, text, &out)
	if out.Total != seeded {
		t.Fatalf("total=%d, want %d", out.Total, seeded)
	}
	if out.Shown != maxListLimit || len(out.Tasks) != maxListLimit {
		t.Fatalf("shown=%d len(tasks)=%d, want %d (the hard cap) - limit=10000 must never bypass it", out.Shown, len(out.Tasks), maxListLimit)
	}
	wantNote := fmt.Sprintf("%d of %d", maxListLimit, seeded)
	if !strings.Contains(out.Note, wantNote) || !strings.Contains(out.Note, fmt.Sprintf("capped at %d", maxListLimit)) {
		t.Fatalf("note = %q, want it to contain %q and the cap value", out.Note, wantNote)
	}
}

// TestE2EContextBodyCapped: pm_context returns doing tasks with the body
// capped at contextBodyLimit + a pointer to pm_get_task, and only when the
// task has no brief; a brief is the cold start by itself and stays full.
func TestE2EContextBodyCapped(t *testing.T) {
	store, task := setupMCPTestStore(t)
	brief := task.Meta.Brief
	task.Meta.Brief = ""
	task.Body = strings.Repeat("x", 10000)
	storage.WriteTask(task)
	sess := startMCP(t, store)

	text, isErr := call(t, sess, "pm_context", map[string]any{"project": "test"})
	if isErr {
		t.Fatalf("pm_context error: %s", text)
	}
	var out struct {
		DoingTasks []struct {
			Body  string `json:"body"`
			Brief string `json:"brief"`
		} `json:"doing_tasks"`
	}
	mustUnmarshal(t, text, &out)
	if len(out.DoingTasks) != 1 {
		t.Fatalf("want 1 doing task, got %d", len(out.DoingTasks))
	}
	body := out.DoingTasks[0].Body
	if len(body) > contextBodyLimit+100 {
		t.Fatalf("body not capped: %d chars", len(body))
	}
	if !strings.Contains(body, "pm_get_task") {
		t.Fatalf("capped body must point to pm_get_task, got tail %q", body[len(body)-80:])
	}
	// A short body passes through untouched.
	task.Body = "short body"
	storage.WriteTask(task)
	text, _ = call(t, sess, "pm_context", map[string]any{"project": "test"})
	mustUnmarshal(t, text, &out)
	if out.DoingTasks[0].Body != "short body" {
		t.Fatalf("short body must be untouched, got %q", out.DoingTasks[0].Body)
	}

	task.Meta.Brief = brief
	storage.WriteTask(task)
	text, _ = call(t, sess, "pm_context", map[string]any{"project": "test"})
	if !strings.Contains(text, `"brief":"initial brief"`) || strings.Contains(text, "short body") {
		t.Fatalf("with a brief the body is left out, got %s", text)
	}
}

// execFields is the read side of the executor frontmatter: pm_get_task must
// surface model + epic_mode (and the pre-existing mode) so a prep skill can
// see what it wrote.
type execFields struct {
	ID         string `json:"id"`
	Mode       string `json:"mode"`
	Model      string `json:"model"`
	EpicMode   string `json:"epic_mode"`
	FinishMode string `json:"finish_mode"`
	Runtime    string `json:"runtime"`
}

func getExecFields(t *testing.T, sess *mcp.ClientSession, id string) execFields {
	t.Helper()
	text, isErr := call(t, sess, "pm_get_task", map[string]any{"project": "test", "task_id": id})
	if isErr {
		t.Fatalf("get_task error: %s", text)
	}
	var got execFields
	mustUnmarshal(t, text, &got)
	return got
}

// TestE2EEpicModeAndModel drives the real handlers for the executor fields:
// epic_mode is settable via add + update (with ValidateEpicMode at write) and
// both model and epic_mode come back out of pm_get_task.
func TestE2EEpicModeAndModel(t *testing.T) {
	store, _ := setupMCPTestStore(t)
	sess := startMCP(t, store)

	t.Run("add sets epic_mode and model, get returns both", func(t *testing.T) {
		text, isErr := call(t, sess, "pm_add_task", map[string]any{
			"project": "test", "title": "Batch tracker",
			"epic_mode": storage.EpicModeIndependent,
			"model":     "sonnet",
			"mode":      "manual",
		})
		if isErr {
			t.Fatalf("add_task error: %s", text)
		}
		var added execFields
		mustUnmarshal(t, text, &added)

		// on disk (the add handler's own result is not the only witness)
		onDisk, err := store.FindTask("test", added.ID)
		if err != nil {
			t.Fatal(err)
		}
		if onDisk.Meta.EpicMode != storage.EpicModeIndependent {
			t.Errorf("on-disk epic_mode = %q, want %q", onDisk.Meta.EpicMode, storage.EpicModeIndependent)
		}
		if onDisk.Meta.Model != "sonnet" {
			t.Errorf("on-disk model = %q, want sonnet", onDisk.Meta.Model)
		}

		got := getExecFields(t, sess, added.ID)
		if got.EpicMode != storage.EpicModeIndependent {
			t.Errorf("get epic_mode = %q, want %q", got.EpicMode, storage.EpicModeIndependent)
		}
		if got.Model != "sonnet" {
			t.Errorf("get model = %q, want sonnet", got.Model)
		}
		if got.Mode != "manual" {
			t.Errorf("get mode = %q, want manual", got.Mode)
		}
	})

	t.Run("update sets, keeps on omit, clears on empty string", func(t *testing.T) {
		text, isErr := call(t, sess, "pm_add_task", map[string]any{
			"project": "test", "title": "Plain tracker",
		})
		if isErr {
			t.Fatalf("add_task error: %s", text)
		}
		var added execFields
		mustUnmarshal(t, text, &added)
		if added.EpicMode != "" {
			t.Fatalf("fresh task epic_mode = %q, want empty", added.EpicMode)
		}

		// set
		if _, isErr := call(t, sess, "pm_update_task", map[string]any{
			"project": "test", "task_id": added.ID,
			"epic_mode": storage.EpicModeIndependent,
			"model":     "haiku",
		}); isErr {
			t.Fatal("update_task error")
		}
		if got := getExecFields(t, sess, added.ID); got.EpicMode != storage.EpicModeIndependent {
			t.Fatalf("after set, epic_mode = %q", got.EpicMode)
		}

		// omit = unchanged (an unrelated update must not clear it)
		if _, isErr := call(t, sess, "pm_update_task", map[string]any{
			"project": "test", "task_id": added.ID, "brief": "still independent",
		}); isErr {
			t.Fatal("update_task error")
		}
		got := getExecFields(t, sess, added.ID)
		if got.EpicMode != storage.EpicModeIndependent {
			t.Fatalf("omitted epic_mode must be kept, got %q", got.EpicMode)
		}
		if got.Model != "haiku" {
			t.Fatalf("omitted model must be kept, got %q", got.Model)
		}

		// empty string = clear (back to integration mode)
		if _, isErr := call(t, sess, "pm_update_task", map[string]any{
			"project": "test", "task_id": added.ID, "epic_mode": "",
		}); isErr {
			t.Fatal("update_task error")
		}
		if got := getExecFields(t, sess, added.ID); got.EpicMode != "" {
			t.Fatalf("empty epic_mode must clear, got %q", got.EpicMode)
		}
	})

	t.Run("invalid epic_mode rejected on add", func(t *testing.T) {
		before, err := store.GetTasks("test")
		if err != nil {
			t.Fatal(err)
		}
		text, isErr := call(t, sess, "pm_add_task", map[string]any{
			"project": "test", "title": "Bad tracker", "epic_mode": "INDEPENDENT",
		})
		if !isErr {
			t.Fatalf("invalid epic_mode must be a tool error, got: %s", text)
		}
		// Pin the message to ValidateEpicMode's own wording: a bare "epic_mode"
		// substring would also match an SDK-level schema/decode rejection, so the
		// assertion would survive the validator being dropped.
		if !strings.Contains(text, "invalid epic_mode") {
			t.Errorf("error must come from ValidateEpicMode, got: %s", text)
		}
		after, err := store.GetTasks("test")
		if err != nil {
			t.Fatal(err)
		}
		if len(after) != len(before) {
			t.Errorf("rejected add must not create a task (%d -> %d)", len(before), len(after))
		}
	})

	t.Run("invalid epic_mode rejected on update, whole call rolls back", func(t *testing.T) {
		before, err := store.FindTask("test", "t-1")
		if err != nil {
			t.Fatal(err)
		}
		// Co-pass title: the handler assigns it into the in-memory task BEFORE
		// it reaches the epic_mode check, so this is the field that would leak
		// if the rejected call ever made it to a write.
		text, isErr := call(t, sess, "pm_update_task", map[string]any{
			"project": "test", "task_id": "t-1",
			"epic_mode": "batch", "title": "should not be written",
		})
		if !isErr {
			t.Fatalf("invalid epic_mode must be a tool error, got: %s", text)
		}
		if !strings.Contains(text, "invalid epic_mode") {
			t.Errorf("error must come from ValidateEpicMode, got: %s", text)
		}
		reloaded, err := store.FindTask("test", "t-1")
		if err != nil {
			t.Fatal(err)
		}
		if reloaded.Meta.EpicMode != "" {
			t.Errorf("on-disk epic_mode = %q, want empty (write must not go through)", reloaded.Meta.EpicMode)
		}
		if reloaded.Meta.Title != before.Meta.Title {
			t.Errorf("co-passed title was persisted by a rejected update: %q -> %q", before.Meta.Title, reloaded.Meta.Title)
		}
	})
}

// TestE2EFinishMode drives the real handlers for the tracker's finish_mode -
// the field that decides whether `pm run-epic` chains its own acceptance. Same
// contract as epic_mode: set at add, tri-state at update, returned by get,
// invalid values refused before anything is written.
func TestE2EFinishMode(t *testing.T) {
	store, _ := setupMCPTestStore(t)
	sess := startMCP(t, store)

	t.Run("add sets finish_mode, get returns it", func(t *testing.T) {
		text, isErr := call(t, sess, "pm_add_task", map[string]any{
			"project": "test", "title": "Nightly batch", "finish_mode": storage.FinishModeAuto,
		})
		if isErr {
			t.Fatalf("add_task error: %s", text)
		}
		var added execFields
		mustUnmarshal(t, text, &added)
		if added.FinishMode != storage.FinishModeAuto {
			t.Errorf("add result finish_mode = %q, want %q", added.FinishMode, storage.FinishModeAuto)
		}
		onDisk, err := store.FindTask("test", added.ID)
		if err != nil {
			t.Fatal(err)
		}
		if onDisk.Meta.FinishMode != storage.FinishModeAuto {
			t.Errorf("on-disk finish_mode = %q, want %q", onDisk.Meta.FinishMode, storage.FinishModeAuto)
		}
		if got := getExecFields(t, sess, added.ID); got.FinishMode != storage.FinishModeAuto {
			t.Errorf("get finish_mode = %q, want %q", got.FinishMode, storage.FinishModeAuto)
		}
	})

	t.Run("update sets, keeps on omit, clears on empty string", func(t *testing.T) {
		text, isErr := call(t, sess, "pm_add_task", map[string]any{"project": "test", "title": "Plain batch"})
		if isErr {
			t.Fatalf("add_task error: %s", text)
		}
		var added execFields
		mustUnmarshal(t, text, &added)
		if added.FinishMode != "" {
			t.Fatalf("fresh task finish_mode = %q, want empty", added.FinishMode)
		}

		if _, isErr := call(t, sess, "pm_update_task", map[string]any{
			"project": "test", "task_id": added.ID, "finish_mode": storage.FinishModeAuto,
		}); isErr {
			t.Fatal("update_task error")
		}
		if got := getExecFields(t, sess, added.ID); got.FinishMode != storage.FinishModeAuto {
			t.Fatalf("after set, finish_mode = %q", got.FinishMode)
		}

		// omit = unchanged. This is the case that actually bites: an unrelated
		// brief update silently turning the chain off would only be noticed the
		// morning the acceptance did not happen.
		if _, isErr := call(t, sess, "pm_update_task", map[string]any{
			"project": "test", "task_id": added.ID, "brief": "still chaining",
		}); isErr {
			t.Fatal("update_task error")
		}
		if got := getExecFields(t, sess, added.ID); got.FinishMode != storage.FinishModeAuto {
			t.Fatalf("omitted finish_mode must be kept, got %q", got.FinishMode)
		}

		// explicit "off" is a value of its own, not a clear
		if _, isErr := call(t, sess, "pm_update_task", map[string]any{
			"project": "test", "task_id": added.ID, "finish_mode": storage.FinishModeOff,
		}); isErr {
			t.Fatal("update_task error")
		}
		if got := getExecFields(t, sess, added.ID); got.FinishMode != storage.FinishModeOff {
			t.Fatalf("after off, finish_mode = %q", got.FinishMode)
		}

		// empty string = clear
		if _, isErr := call(t, sess, "pm_update_task", map[string]any{
			"project": "test", "task_id": added.ID, "finish_mode": "",
		}); isErr {
			t.Fatal("update_task error")
		}
		if got := getExecFields(t, sess, added.ID); got.FinishMode != "" {
			t.Fatalf("empty finish_mode must clear, got %q", got.FinishMode)
		}
	})

	t.Run("invalid finish_mode rejected on add, no phantom task", func(t *testing.T) {
		before, err := store.GetTasks("test")
		if err != nil {
			t.Fatal(err)
		}
		text, isErr := call(t, sess, "pm_add_task", map[string]any{
			"project": "test", "title": "Bad batch", "finish_mode": "AUTO",
		})
		if !isErr {
			t.Fatalf("invalid finish_mode must be a tool error, got: %s", text)
		}
		// ValidateFinishMode's own wording, for the same reason the epic_mode
		// test pins it: a bare "finish_mode" would also match an SDK decode error.
		if !strings.Contains(text, "invalid finish_mode") {
			t.Errorf("error must come from ValidateFinishMode, got: %s", text)
		}
		after, err := store.GetTasks("test")
		if err != nil {
			t.Fatal(err)
		}
		if len(after) != len(before) {
			t.Errorf("rejected add must not create a task (%d -> %d)", len(before), len(after))
		}
	})

	t.Run("invalid finish_mode rejected on update, whole call rolls back", func(t *testing.T) {
		before, err := store.FindTask("test", "t-1")
		if err != nil {
			t.Fatal(err)
		}
		text, isErr := call(t, sess, "pm_update_task", map[string]any{
			"project": "test", "task_id": "t-1",
			"finish_mode": "nightly", "title": "should not be written",
		})
		if !isErr {
			t.Fatalf("invalid finish_mode must be a tool error, got: %s", text)
		}
		if !strings.Contains(text, "invalid finish_mode") {
			t.Errorf("error must come from ValidateFinishMode, got: %s", text)
		}
		reloaded, err := store.FindTask("test", "t-1")
		if err != nil {
			t.Fatal(err)
		}
		if reloaded.Meta.FinishMode != "" {
			t.Errorf("on-disk finish_mode = %q, want empty (write must not go through)", reloaded.Meta.FinishMode)
		}
		if reloaded.Meta.Title != before.Meta.Title {
			t.Errorf("co-passed title was persisted by a rejected update: %q -> %q", before.Meta.Title, reloaded.Meta.Title)
		}
	})
}

// TestE2ERuntime drives the real handlers for a sub's runtime field - the
// per-task opt-in to the executor's runtime phase (pm-cli-122). Same contract
// as finish_mode: set at add, tri-state at update, returned by get, invalid
// values refused before anything is written. The omit-keeps case matters most
// here: the opt-in is a field precisely so an unrelated update (a re-tag, a
// brief) cannot silently drop it the way a replaced tags list would.
func TestE2ERuntime(t *testing.T) {
	store, _ := setupMCPTestStore(t)
	sess := startMCP(t, store)

	t.Run("add sets runtime, get returns it", func(t *testing.T) {
		text, isErr := call(t, sess, "pm_add_task", map[string]any{
			"project": "test", "title": "Visual sub", "runtime": storage.RuntimeOn,
		})
		if isErr {
			t.Fatalf("add_task error: %s", text)
		}
		var added execFields
		mustUnmarshal(t, text, &added)
		onDisk, err := store.FindTask("test", added.ID)
		if err != nil {
			t.Fatal(err)
		}
		if onDisk.Meta.Runtime != storage.RuntimeOn {
			t.Errorf("on-disk runtime = %q, want on", onDisk.Meta.Runtime)
		}
		if got := getExecFields(t, sess, added.ID); got.Runtime != storage.RuntimeOn {
			t.Errorf("get runtime = %q, want on", got.Runtime)
		}
	})

	t.Run("update sets, keeps on omit (a re-tag included), clears on empty string", func(t *testing.T) {
		text, isErr := call(t, sess, "pm_add_task", map[string]any{"project": "test", "title": "Plain sub"})
		if isErr {
			t.Fatalf("add_task error: %s", text)
		}
		var added execFields
		mustUnmarshal(t, text, &added)
		if got := getExecFields(t, sess, added.ID); got.Runtime != "" {
			t.Fatalf("fresh task runtime = %q, want empty", got.Runtime)
		}
		if _, isErr := call(t, sess, "pm_update_task", map[string]any{
			"project": "test", "task_id": added.ID, "runtime": storage.RuntimeOn,
		}); isErr {
			t.Fatal("update_task error")
		}
		if got := getExecFields(t, sess, added.ID); got.Runtime != storage.RuntimeOn {
			t.Fatalf("after set, runtime = %q", got.Runtime)
		}
		if _, isErr := call(t, sess, "pm_update_task", map[string]any{
			"project": "test", "task_id": added.ID, "tags": []string{"ui"}, "brief": "still visual",
		}); isErr {
			t.Fatal("update_task error")
		}
		if got := getExecFields(t, sess, added.ID); got.Runtime != storage.RuntimeOn {
			t.Fatalf("omitted runtime must survive a re-tag, got %q", got.Runtime)
		}
		if _, isErr := call(t, sess, "pm_update_task", map[string]any{
			"project": "test", "task_id": added.ID, "runtime": storage.RuntimeOff,
		}); isErr {
			t.Fatal("update_task error")
		}
		if got := getExecFields(t, sess, added.ID); got.Runtime != storage.RuntimeOff {
			t.Fatalf("after off, runtime = %q", got.Runtime)
		}
		if _, isErr := call(t, sess, "pm_update_task", map[string]any{
			"project": "test", "task_id": added.ID, "runtime": "",
		}); isErr {
			t.Fatal("update_task error")
		}
		if got := getExecFields(t, sess, added.ID); got.Runtime != "" {
			t.Fatalf("empty runtime must clear, got %q", got.Runtime)
		}
	})

	t.Run("invalid runtime rejected on add and update, nothing written", func(t *testing.T) {
		before, err := store.GetTasks("test")
		if err != nil {
			t.Fatal(err)
		}
		text, isErr := call(t, sess, "pm_add_task", map[string]any{
			"project": "test", "title": "Bad sub", "runtime": "true",
		})
		if !isErr || !strings.Contains(text, "invalid runtime") {
			t.Fatalf("invalid runtime must be ValidateRuntime's error, got: %s", text)
		}
		after, err := store.GetTasks("test")
		if err != nil {
			t.Fatal(err)
		}
		if len(after) != len(before) {
			t.Errorf("rejected add must not create a task (%d -> %d)", len(before), len(after))
		}
		text, isErr = call(t, sess, "pm_update_task", map[string]any{
			"project": "test", "task_id": "t-1", "runtime": "sim", "title": "should not be written",
		})
		if !isErr || !strings.Contains(text, "invalid runtime") {
			t.Fatalf("invalid runtime must be ValidateRuntime's error, got: %s", text)
		}
		reloaded, err := store.FindTask("test", "t-1")
		if err != nil {
			t.Fatal(err)
		}
		if reloaded.Meta.Runtime != "" || reloaded.Meta.Title == "should not be written" {
			t.Errorf("rejected update wrote through: runtime=%q title=%q", reloaded.Meta.Runtime, reloaded.Meta.Title)
		}
	})
}

// writeTaskFor is a terse task writer for the payload-shape tests.
func writeTaskFor(t *testing.T, store *storage.Store, id, parent string, status storage.TaskStatus, brief string) {
	t.Helper()
	task := &storage.Task{
		Meta: storage.TaskMeta{
			ID: id, Title: "Task " + id, Status: status, Parent: parent,
			Created: "2025-01-01", Updated: "2025-01-02", Brief: brief,
		},
		Body:     strings.Repeat("body ", 200),
		FilePath: filepath.Join(store.Root, "test", id+".md"),
		Project:  "test",
	}
	if err := storage.WriteTask(task); err != nil {
		t.Fatalf("write %s: %v", id, err)
	}
}

// TestE2EContextRollupIsCompressed pins the pm_context size contract (pm-cli-50:
// the MCP payload hit 61k chars and blew the tool's token limit while the same
// rollup from the terminal was 15k). The rollup is a summary: every brief in it
// is one line and a finished tracker drops its children. Full briefs stay one
// pm_get_task away.
func TestE2EContextRollupIsCompressed(t *testing.T) {
	store, _ := setupMCPTestStore(t)
	fatBrief := "**headline of the brief**\n" + strings.Repeat("padding line that must never reach pm_context\n", 60)

	// An open tracker nobody is on: the next open child, briefs compress.
	writeTaskFor(t, store, "t-10", "", storage.StatusDoing, fatBrief)
	for i := 1; i <= 3; i++ {
		writeTaskFor(t, store, fmt.Sprintf("t-10-%d", i), "t-10", storage.StatusTodo, fatBrief)
	}
	// A finished tracker: counted in trackers_note, not listed.
	writeTaskFor(t, store, "t-20", "", storage.StatusDone, fatBrief)
	for i := 1; i <= 4; i++ {
		writeTaskFor(t, store, fmt.Sprintf("t-20-%d", i), "t-20", storage.StatusDone, fatBrief)
	}

	// A focus plan pointing at a fat-brief task.
	if _, err := storage.TogglePlanToday(store, "test", "t-10", time.Now()); err != nil {
		t.Fatal(err)
	}

	sess := startMCP(t, store)
	text, isErr := call(t, sess, "pm_context", map[string]any{"project": "test"})
	if isErr {
		t.Fatalf("pm_context error: %s", text)
	}

	var out struct {
		Trackers []struct {
			ID              string `json:"id"`
			BriefLine       string `json:"brief_line"`
			Total           int    `json:"total"`
			ChildrenOmitted bool   `json:"children_omitted"`
			Children        []struct {
				ID        string `json:"id"`
				BriefLine string `json:"brief_line"`
			} `json:"children"`
		} `json:"trackers"`
		TrackersNote string `json:"trackers_note"`
		FocusTasks   []struct {
			ID    string `json:"id"`
			Brief string `json:"brief"`
		} `json:"focus_tasks"`
	}
	mustUnmarshal(t, text, &out)

	byID := map[string]int{}
	for i, tr := range out.Trackers {
		byID[tr.ID] = i
		if strings.Contains(tr.BriefLine, "\n") {
			t.Errorf("tracker %s brief_line is multi-line: %q", tr.ID, tr.BriefLine)
		}
		if tr.BriefLine != "headline of the brief" {
			t.Errorf("tracker %s brief_line = %q, want the compressed headline", tr.ID, tr.BriefLine)
		}
		for _, c := range tr.Children {
			if strings.Contains(c.BriefLine, "\n") {
				t.Errorf("child %s brief_line is multi-line: %q", c.ID, c.BriefLine)
			}
		}
	}

	open := out.Trackers[byID["t-10"]]
	if len(open.Children) != 1 || open.Children[0].ID != "t-10-1" || open.Total != 3 {
		t.Errorf("open tracker: children=%+v total=%d, want the next open one of 3", open.Children, open.Total)
	}
	if _, listed := byID["t-20"]; listed || !strings.Contains(out.TrackersNote, "1 finished") {
		t.Errorf("finished tracker listed=%v, note=%q, want it only counted", listed, out.TrackersNote)
	}

	if len(out.FocusTasks) != 1 || strings.Contains(out.FocusTasks[0].Brief, "\n") {
		t.Errorf("focus task brief must be one line, got %q", out.FocusTasks[0].Brief)
	}

	// The padding text exists on 9 tasks; not one line of it may reach the rollup.
	if n := strings.Count(text, "padding line"); n != 0 {
		t.Errorf("payload leaks %d padding lines - a full brief reached pm_context", n)
	}

	// pm_get_task is the escape hatch: it still returns the whole brief.
	full, isErr := call(t, sess, "pm_get_task", map[string]any{"project": "test", "task_id": "t-10"})
	if isErr {
		t.Fatalf("pm_get_task error: %s", full)
	}
	var detail struct {
		Brief string `json:"brief"`
	}
	mustUnmarshal(t, full, &detail)
	if detail.Brief != fatBrief {
		t.Errorf("pm_get_task must return the full brief, got %d of %d chars", len(detail.Brief), len(fatBrief))
	}
}

// TestE2EContextCwdMissNote: a cwd that matches no configured project must be
// distinguishable from "no project was requested" - both fall back to the
// same cross-project dump, but only the cwd-miss case carries a note so the
// agent knows auto-detection failed rather than assuming full coverage.
func TestE2EContextCwdMissNote(t *testing.T) {
	store, _ := setupMCPTestStore(t)
	sess := startMCP(t, store)

	t.Run("no project, no cwd: cross-project fallback with no note", func(t *testing.T) {
		text, isErr := call(t, sess, "pm_context", nil)
		if isErr {
			t.Fatalf("pm_context error: %s", text)
		}
		var out struct {
			Projects []map[string]any `json:"projects"`
			Note     string           `json:"note"`
		}
		mustUnmarshal(t, text, &out)
		if len(out.Projects) != 1 {
			t.Fatalf("want cross-project fallback with 1 project, got %d", len(out.Projects))
		}
		if out.Note != "" {
			t.Fatalf("no cwd was given - note must be empty, got %q", out.Note)
		}
	})

	t.Run("cwd matches no project: cross-project fallback with a note", func(t *testing.T) {
		text, isErr := call(t, sess, "pm_context", map[string]any{"cwd": "/home/user/unregistered-repo"})
		if isErr {
			t.Fatalf("pm_context error: %s", text)
		}
		var out struct {
			Projects []map[string]any `json:"projects"`
			Note     string           `json:"note"`
		}
		mustUnmarshal(t, text, &out)
		if len(out.Projects) != 1 {
			t.Fatalf("cwd miss must still preserve the cross-project fallback, got %d projects", len(out.Projects))
		}
		if !strings.Contains(out.Note, "/home/user/unregistered-repo") || !strings.Contains(out.Note, "no configured project") {
			t.Fatalf("note must name the mismatched cwd, got %q", out.Note)
		}
	})

	t.Run("cwd matches a project: no note, project-scoped context", func(t *testing.T) {
		text, isErr := call(t, sess, "pm_context", map[string]any{"cwd": "/home/user/test"})
		if isErr {
			t.Fatalf("pm_context error: %s", text)
		}
		var out struct {
			Project struct {
				Slug string `json:"slug"`
			} `json:"project"`
			Note string `json:"note"`
		}
		mustUnmarshal(t, text, &out)
		if out.Project.Slug != "test" {
			t.Fatalf("cwd match must resolve to project scope, got %+v", out)
		}
		if out.Note != "" {
			t.Fatalf("a resolved cwd must not carry a miss note, got %q", out.Note)
		}
	})
}

// TestE2ECrossProjectContextCompressesBriefs: the no-project branch of
// pm_context spans every active project, so its doing-task briefs compress like
// any other listing (the project-scoped branch keeps them whole on purpose).
// TestE2EListProjects drives the real pm_list_projects handler: task counts
// per status and the archived flag come from the store, not a re-simulation.
func TestE2EListProjects(t *testing.T) {
	store, _ := setupMCPTestStore(t)
	sess := startMCP(t, store)

	text, isErr := call(t, sess, "pm_list_projects", nil)
	if isErr {
		t.Fatalf("list_projects error: %s", text)
	}
	var out struct {
		Projects []struct {
			Slug       string         `json:"slug"`
			Name       string         `json:"name"`
			Archived   bool           `json:"archived"`
			TaskCounts map[string]int `json:"task_counts"`
		} `json:"projects"`
		Note string `json:"note"`
	}
	mustUnmarshal(t, text, &out)
	if len(out.Projects) != 1 || out.Projects[0].Slug != "test" {
		t.Fatalf("want 1 project 'test', got %+v", out.Projects)
	}
	if out.Projects[0].TaskCounts["doing"] != 1 {
		t.Fatalf("task_counts[doing] = %d, want 1", out.Projects[0].TaskCounts["doing"])
	}
	if out.Projects[0].Archived {
		t.Fatal("fresh project must not be archived")
	}
	if out.Note != "" {
		t.Fatalf("want no warnings, got note %q", out.Note)
	}
}

// TestE2EListProjectsEmpty: no projects must serialize the projects field as
// [] not null - a nil slice through json.Marshal renders "null", which
// breaks a caller that assumes it always gets an array.
func TestE2EListProjectsEmpty(t *testing.T) {
	store := &storage.Store{Root: t.TempDir()}
	sess := startMCP(t, store)

	text, isErr := call(t, sess, "pm_list_projects", nil)
	if isErr {
		t.Fatalf("list_projects error: %s", text)
	}
	if strings.TrimSpace(text) != `{"projects":[]}` {
		t.Fatalf("empty project list must serialize as {\"projects\":[]}, got %q", text)
	}
}

// writeCorruptProjectYAML overwrites a project dir's project.yaml with
// content that fails yaml.Unmarshal into storage.Project (a plain scalar,
// not a map) - simulating a hand-edit gone wrong or partial-write corruption.
func writeCorruptProjectYAML(t *testing.T, root, slug string) {
	t.Helper()
	dir := filepath.Join(root, slug)
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "project.yaml"), []byte("not-a-map\n"), 0644); err != nil {
		t.Fatalf("write corrupt project.yaml: %v", err)
	}
}

// TestE2EProjectContextUnreadableProjectErrors: a corrupt project.yaml for
// THE project the caller explicitly asked about must surface as a tool
// error, never a plausible empty context - the bug this task closes.
func TestE2EProjectContextUnreadableProjectErrors(t *testing.T) {
	store, _ := setupMCPTestStore(t)
	writeCorruptProjectYAML(t, store.Root, "broken")
	sess := startMCP(t, store)

	text, isErr := call(t, sess, "pm_context", map[string]any{"project": "broken"})
	if !isErr {
		t.Fatalf("pm_context for a corrupt project.yaml must be a tool error, got: %s", text)
	}
	if !strings.Contains(text, `project "broken"`) {
		t.Fatalf("error must name the broken slug, got: %s", text)
	}
}

// makeTaskDirUnlistable isolates the GetTasks failure path from the
// GetProject one: the directory keeps its execute (traverse) bit so
// os.Stat/os.ReadFile on project.yaml inside it still succeed, but loses its
// read bit so os.ReadDir (what GetTasks/ReadTasksFromDir calls) fails - a
// project.yaml that parses fine, sitting in a dir that can't be listed.
func makeTaskDirUnlistable(t *testing.T, root, slug string) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("running as root bypasses directory permission checks")
	}
	dir := filepath.Join(root, slug)
	if err := os.Chmod(dir, 0311); err != nil {
		t.Fatalf("chmod %s: %v", dir, err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0755) })
}

// TestE2EProjectContextUnreadableTaskDirErrors: GetProject succeeds (valid
// project.yaml) but GetTasks fails (unreadable task dir) - the other half of
// projectContext's two read calls, and the "unreadable dir" case named in
// the AC alongside "unparsable project.yaml".
func TestE2EProjectContextUnreadableTaskDirErrors(t *testing.T) {
	store, _ := setupMCPTestStore(t)
	makeTaskDirUnlistable(t, store.Root, "test")
	sess := startMCP(t, store)

	text, isErr := call(t, sess, "pm_context", map[string]any{"project": "test"})
	if !isErr {
		t.Fatalf("pm_context for an unreadable task dir must be a tool error, got: %s", text)
	}
	// Match the message's own `project "<slug>"` prefix, not a bare substring:
	// a permission error already carries the directory path, which ends in the
	// slug, so a bare match passes even when the message never names it.
	if !strings.Contains(text, `project "test"`) {
		t.Fatalf("error must name the slug, got: %s", text)
	}
}

// TestE2ECrossProjectSkipsBrokenProjectWithWarning: one broken project among
// healthy ones must not blank the whole rollup - pm_context's cross-project
// branch and pm_list_projects both keep serving the healthy projects and
// name the broken one in a warning instead of silently dropping it.
func TestE2ECrossProjectSkipsBrokenProjectWithWarning(t *testing.T) {
	store, _ := setupMCPTestStore(t)
	writeCorruptProjectYAML(t, store.Root, "broken")
	sess := startMCP(t, store)

	t.Run("pm_context", func(t *testing.T) {
		text, isErr := call(t, sess, "pm_context", nil)
		if isErr {
			t.Fatalf("pm_context error: %s", text)
		}
		var out struct {
			Projects []struct {
				Slug string `json:"slug"`
			} `json:"projects"`
			Note string `json:"note"`
		}
		mustUnmarshal(t, text, &out)
		if len(out.Projects) != 1 || out.Projects[0].Slug != "test" {
			t.Fatalf("want only the healthy project 'test', got %+v", out.Projects)
		}
		if !strings.Contains(out.Note, `project "broken"`) {
			t.Fatalf("note must name the broken slug, got %q", out.Note)
		}
	})

	t.Run("pm_list_projects", func(t *testing.T) {
		text, isErr := call(t, sess, "pm_list_projects", nil)
		if isErr {
			t.Fatalf("list_projects error: %s", text)
		}
		var out struct {
			Projects []struct {
				Slug string `json:"slug"`
			} `json:"projects"`
			Note string `json:"note"`
		}
		mustUnmarshal(t, text, &out)
		if len(out.Projects) != 1 || out.Projects[0].Slug != "test" {
			t.Fatalf("want only the healthy project 'test', got %+v", out.Projects)
		}
		if !strings.Contains(out.Note, `project "broken"`) {
			t.Fatalf("note must name the broken slug, got %q", out.Note)
		}
	})
}

// TestE2ECrossProjectSkipsUnreadableTaskDirWithWarning: the GetTasks-failure
// half of the skip+warn contract (as opposed to GetProject-failure, covered
// above) - a project.yaml that parses fine sitting in a dir GetTasks can't
// list must be skipped with a warning too, from both cross-project entry
// points, not just the project-scoped one.
func TestE2ECrossProjectSkipsUnreadableTaskDirWithWarning(t *testing.T) {
	store, _ := setupMCPTestStore(t)
	lockedDir := filepath.Join(store.Root, "locked")
	if err := os.MkdirAll(lockedDir, 0755); err != nil {
		t.Fatalf("mkdir %s: %v", lockedDir, err)
	}
	if err := storage.WriteProject(filepath.Join(lockedDir, "project.yaml"), &storage.Project{Name: "Locked Project", Prefix: "l"}); err != nil {
		t.Fatalf("write locked project.yaml: %v", err)
	}
	makeTaskDirUnlistable(t, store.Root, "locked")
	sess := startMCP(t, store)

	t.Run("pm_context", func(t *testing.T) {
		text, isErr := call(t, sess, "pm_context", nil)
		if isErr {
			t.Fatalf("pm_context error: %s", text)
		}
		var out struct {
			Projects []struct {
				Slug string `json:"slug"`
			} `json:"projects"`
			Note string `json:"note"`
		}
		mustUnmarshal(t, text, &out)
		if len(out.Projects) != 1 || out.Projects[0].Slug != "test" {
			t.Fatalf("want only the healthy project 'test', got %+v", out.Projects)
		}
		if !strings.Contains(out.Note, `project "locked"`) {
			t.Fatalf("note must name the locked slug, got %q", out.Note)
		}
	})

	t.Run("pm_list_projects", func(t *testing.T) {
		text, isErr := call(t, sess, "pm_list_projects", nil)
		if isErr {
			t.Fatalf("list_projects error: %s", text)
		}
		var out struct {
			Projects []struct {
				Slug string `json:"slug"`
			} `json:"projects"`
			Note string `json:"note"`
		}
		mustUnmarshal(t, text, &out)
		if len(out.Projects) != 1 || out.Projects[0].Slug != "test" {
			t.Fatalf("want only the healthy project 'test', got %+v", out.Projects)
		}
		if !strings.Contains(out.Note, `project "locked"`) {
			t.Fatalf("note must name the locked slug, got %q", out.Note)
		}
	})
}

// TestE2ERootUnlistableErrors: the pm root itself being unreadable (not a
// single project dir) must surface as a tool error too, from both
// crossProjectContext's ListActiveProjects call and pm_list_projects'
// ListProjects call - regression coverage for the round-1 finding that
// `projects, _ := store.ListActiveProjects()` swallowed exactly this.
func TestE2ERootUnlistableErrors(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as root bypasses directory permission checks")
	}
	store, _ := setupMCPTestStore(t)
	if err := os.Chmod(store.Root, 0311); err != nil {
		t.Fatalf("chmod %s: %v", store.Root, err)
	}
	t.Cleanup(func() { _ = os.Chmod(store.Root, 0755) })
	sess := startMCP(t, store)

	t.Run("pm_context", func(t *testing.T) {
		text, isErr := call(t, sess, "pm_context", nil)
		if !isErr {
			t.Fatalf("pm_context with an unreadable pm root must be a tool error, got: %s", text)
		}
	})

	t.Run("pm_list_projects", func(t *testing.T) {
		text, isErr := call(t, sess, "pm_list_projects", nil)
		if !isErr {
			t.Fatalf("pm_list_projects with an unreadable pm root must be a tool error, got: %s", text)
		}
	})
}

// TestE2ECreateProject drives the real pm_create_project handler end to end:
// project.yaml is written with every field and immediately resolvable
// through the store. Also covers the duplicate-slug and slug-validation
// rejections (path separators / "..", non-canonical casing).
func TestE2ECreateProject(t *testing.T) {
	store, _ := setupMCPTestStore(t)
	sess := startMCP(t, store)

	text, isErr := call(t, sess, "pm_create_project", map[string]any{
		"slug":  "newproj",
		"name":  "New Project",
		"path":  "/home/user/newproj",
		"stack": "Go",
		"tags":  []string{"client-a"},
		"links": map[string]string{"repo": "https://x/newproj"},
	})
	if isErr {
		t.Fatalf("create_project error: %s", text)
	}
	proj, err := store.GetProject("newproj")
	if err != nil {
		t.Fatalf("project not created: %v", err)
	}
	if proj.Name != "New Project" || proj.Stack != "Go" || proj.Path != "/home/user/newproj" {
		t.Fatalf("project fields wrong: %+v", proj)
	}
	if proj.Links["repo"] != "https://x/newproj" {
		t.Fatalf("links: %v", proj.Links)
	}
	if len(proj.Tags) != 1 || proj.Tags[0] != "client-a" {
		t.Fatalf("tags: %v", proj.Tags)
	}

	t.Run("duplicate slug rejected", func(t *testing.T) {
		text, isErr := call(t, sess, "pm_create_project", map[string]any{"slug": "newproj"})
		if !isErr {
			t.Fatalf("duplicate slug must be a tool error, got: %s", text)
		}
	})

	t.Run("path-escaping slug rejected", func(t *testing.T) {
		before, _ := store.ListProjects()
		text, isErr := call(t, sess, "pm_create_project", map[string]any{"slug": "../evil"})
		if !isErr {
			t.Fatalf("path-escaping slug must be a tool error, got: %s", text)
		}
		after, _ := store.ListProjects()
		if len(after) != len(before) {
			t.Fatalf("rejected slug must not create a project, before=%d after=%d", len(before), len(after))
		}
	})

	t.Run("non-canonical slug rejected", func(t *testing.T) {
		text, isErr := call(t, sess, "pm_create_project", map[string]any{"slug": "NewProj2"})
		if !isErr {
			t.Fatalf("non-canonical slug must be a tool error, got: %s", text)
		}
	})

	// A case-only collision must be rejected too: on the default
	// case-insensitive-but-preserving macOS filesystem, ProjectDir("mixedcase")
	// and ProjectDir("MixedCase") are the SAME directory - an exact-case-only
	// duplicate check would miss this and MkdirAll/writeProject would silently
	// splice the new project's fields into the existing one's project.yaml.
	// The pre-existing slug here is planted on disk directly, bypassing
	// Store.CreateProject: that path now runs ValidateSlug (pm-cli-74-1) and
	// would reject a mixed-case slug, but such dirs EXIST in real data from
	// before the check, and the handler must still refuse to collide with one.
	if err := os.MkdirAll(store.ProjectDir("MixedCase"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := storage.WriteProject(store.ProjectYAML("MixedCase"), &storage.Project{Name: "Mixed"}); err != nil {
		t.Fatal(err)
	}
	t.Run("case-insensitive collision rejected", func(t *testing.T) {
		text, isErr := call(t, sess, "pm_create_project", map[string]any{"slug": "mixedcase"})
		if !isErr {
			t.Fatalf("case-insensitive slug collision must be a tool error, got: %s", text)
		}
		proj, err := store.GetProject("MixedCase")
		if err != nil {
			t.Fatal(err)
		}
		if proj.Name != "Mixed" {
			t.Fatalf("rejected create must not clobber the existing project, got name %q", proj.Name)
		}
	})
}

// TestE2EUpdateProjectStatuses: replacing statuses with a set that would
// orphan tasks currently sitting on a dropped status is rejected (0.29.2
// closed this bug class for MoveTask/pm_update_task; this closes it for the
// statuses list itself). A safe replacement still goes through, and archived
// is exempt (system-level, never a project status).
func TestE2EUpdateProjectStatuses(t *testing.T) {
	store, _ := setupMCPTestStore(t)
	sess := startMCP(t, store)

	// t-1 sits on "doing" - dropping it must be rejected.
	text, isErr := call(t, sess, "pm_update_project", map[string]any{
		"project":  "test",
		"statuses": []string{"todo", "done"},
	})
	if !isErr {
		t.Fatalf("statuses dropping an occupied status must be a tool error, got: %s", text)
	}
	if !strings.Contains(text, "doing") {
		t.Fatalf("error must name the orphaned status, got: %s", text)
	}
	proj, err := store.GetProject("test")
	if err != nil {
		t.Fatal(err)
	}
	if len(proj.Statuses) != 0 {
		t.Fatalf("rejected update must not touch statuses, got %v", proj.Statuses)
	}

	// A superset (keeps doing) is fine.
	text, isErr = call(t, sess, "pm_update_project", map[string]any{
		"project":  "test",
		"statuses": []string{"todo", "doing", "waiting", "done", "review"},
	})
	if isErr {
		t.Fatalf("safe statuses replacement rejected: %s", text)
	}
	proj, err = store.GetProject("test")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, s := range proj.Statuses {
		if s == "review" {
			found = true
		}
	}
	if !found {
		t.Fatalf("statuses not applied: %v", proj.Statuses)
	}

	// An empty list resets the project back to DefaultStatuses - the only way
	// this schema exposes to do that. t-1 sits on "doing", which IS a default
	// status, so this must be accepted: the check has to compare against the
	// EFFECTIVE post-reset set (DefaultStatuses), not the empty literal.
	text, isErr = call(t, sess, "pm_update_project", map[string]any{
		"project":  "test",
		"statuses": []string{},
	})
	if isErr {
		t.Fatalf("resetting statuses to defaults must not falsely orphan a task on a default status: %s", text)
	}
	proj, err = store.GetProject("test")
	if err != nil {
		t.Fatal(err)
	}
	if len(proj.Statuses) != 0 {
		t.Fatalf("empty statuses must reset to defaults (stored as empty), got %v", proj.Statuses)
	}
}

// TestE2EUpdateTaskTriState: branch/parent/brief/ac follow the same
// tri-state pattern as mode/model/epic_mode (omit = keep current, empty
// string = clear) - before this they used the old `if in.X != ""` pattern
// and could never be cleared through MCP. Title stays required-non-empty:
// an explicit empty string is ignored, not treated as a clear.
func TestE2EUpdateTaskTriState(t *testing.T) {
	store, _ := setupMCPTestStore(t)
	sess := startMCP(t, store)

	// set all four
	if _, isErr := call(t, sess, "pm_update_task", map[string]any{
		"project": "test", "task_id": "t-1",
		"branch": "feat/x", "parent": "t-parent", "brief": "b1", "ac": "a1",
	}); isErr {
		t.Fatal("update_task error")
	}
	task, err := store.FindTask("test", "t-1")
	if err != nil {
		t.Fatal(err)
	}
	if task.Meta.Branch != "feat/x" || task.Meta.Parent != "t-parent" || task.Meta.Brief != "b1" || task.Meta.AC != "a1" {
		t.Fatalf("fields not set: %+v", task.Meta)
	}

	// omit = keep current (an unrelated update must not clear any of them)
	if _, isErr := call(t, sess, "pm_update_task", map[string]any{
		"project": "test", "task_id": "t-1", "title": "still here",
	}); isErr {
		t.Fatal("update_task error")
	}
	task, err = store.FindTask("test", "t-1")
	if err != nil {
		t.Fatal(err)
	}
	if task.Meta.Branch != "feat/x" || task.Meta.Parent != "t-parent" || task.Meta.Brief != "b1" || task.Meta.AC != "a1" {
		t.Fatalf("omitted fields must be kept: %+v", task.Meta)
	}
	if task.Meta.Title != "still here" {
		t.Fatalf("title = %q, want updated", task.Meta.Title)
	}

	// explicit empty title is ignored, not a clear
	if _, isErr := call(t, sess, "pm_update_task", map[string]any{
		"project": "test", "task_id": "t-1", "title": "",
	}); isErr {
		t.Fatal("update_task error")
	}
	task, err = store.FindTask("test", "t-1")
	if err != nil {
		t.Fatal(err)
	}
	if task.Meta.Title != "still here" {
		t.Fatalf("empty title must not clear it, got %q", task.Meta.Title)
	}

	// empty string = clear
	if _, isErr := call(t, sess, "pm_update_task", map[string]any{
		"project": "test", "task_id": "t-1",
		"branch": "", "parent": "", "brief": "", "ac": "",
	}); isErr {
		t.Fatal("update_task error")
	}
	task, err = store.FindTask("test", "t-1")
	if err != nil {
		t.Fatal(err)
	}
	if task.Meta.Branch != "" || task.Meta.Parent != "" || task.Meta.Brief != "" || task.Meta.AC != "" {
		t.Fatalf("empty string must clear the fields, got %+v", task.Meta)
	}
}

// TestE2EListTasksInvalidStatusRejected: a typo'd status used to silently
// render an empty list; it must now be rejected with the allowed set, both
// project-scoped (against that project's statuses) and cross-project
// (against the union of every project's statuses, matching how the board's
// ALL view counts them). Archived is exempt (system-level) in both cases.
func TestE2EListTasksInvalidStatusRejected(t *testing.T) {
	store, _ := setupMCPTestStore(t)
	sess := startMCP(t, store)

	text, isErr := call(t, sess, "pm_list_tasks", map[string]any{"project": "test", "status": "dnoe"})
	if !isErr {
		t.Fatalf("typo'd status (project-scoped) must be a tool error, got: %s", text)
	}

	text, isErr = call(t, sess, "pm_list_tasks", map[string]any{"status": "dnoe"})
	if !isErr {
		t.Fatalf("typo'd status (cross-project) must be a tool error, got: %s", text)
	}

	if _, isErr = call(t, sess, "pm_list_tasks", map[string]any{"project": "test", "status": "archived"}); isErr {
		t.Fatal("archived must always be a valid list_tasks status filter")
	}
}

// TestE2EListTasksEmptyResultIsEmptyArray: a zero-result listing must
// serialize `tasks` as [] not null, so a caller can range over it without a
// nil check.
func TestE2EListTasksEmptyResultIsEmptyArray(t *testing.T) {
	store, _ := setupMCPTestStore(t)
	sess := startMCP(t, store)

	text, isErr := call(t, sess, "pm_list_tasks", map[string]any{"project": "test", "status": "done"})
	if isErr {
		t.Fatalf("list_tasks error: %s", text)
	}
	if !strings.Contains(text, `"tasks":[]`) {
		t.Fatalf("empty result must serialize tasks as [], got: %s", text)
	}
}

func TestE2ECrossProjectContextCompressesBriefs(t *testing.T) {
	store, task := setupMCPTestStore(t)
	task.Meta.Brief = "headline\nrest of the brief"
	storage.WriteTask(task)

	sess := startMCP(t, store)
	text, isErr := call(t, sess, "pm_context", nil)
	if isErr {
		t.Fatalf("pm_context error: %s", text)
	}
	var out struct {
		Projects []struct {
			DoingTasks []struct {
				Brief string `json:"brief"`
			} `json:"doing_tasks"`
		} `json:"projects"`
	}
	mustUnmarshal(t, text, &out)
	if len(out.Projects) != 1 || len(out.Projects[0].DoingTasks) != 1 {
		t.Fatalf("want 1 project with 1 doing task, got %+v", out.Projects)
	}
	if got := out.Projects[0].DoingTasks[0].Brief; got != "headline" {
		t.Errorf("cross-project brief = %q, want the compressed first line", got)
	}
}

// TestE2EContextCarriesAttention: the cross-project pm_context carries the
// attention block (needs_me / waiting / stuck_projects / counts / wip) and
// the project-scoped one carries it narrowed to the project.
func TestE2EContextCarriesAttention(t *testing.T) {
	store, _ := setupMCPTestStore(t)
	w := &storage.Task{
		Meta:     storage.TaskMeta{ID: "t-7", Title: "Blocked", Status: storage.StatusWaiting, WaitingFor: "client", Created: "2025-01-01", Updated: "2025-01-01T10:00:00+01:00", StatusChanged: "2025-01-01T10:00:00+01:00"},
		FilePath: filepath.Join(store.Root, "test", "t-7.md"), Project: "test",
	}
	if err := storage.WriteTask(w); err != nil {
		t.Fatal(err)
	}
	sess := startMCP(t, store)

	var out struct {
		Attention struct {
			WIP          int                    `json:"wip"`
			NeedsMe      []storage.AttentionRow `json:"needs_me"`
			Waiting      []storage.AttentionRow `json:"waiting"`
			WaitingTotal int                    `json:"waiting_total"`
			Counts       map[string]int         `json:"counts"`
		} `json:"attention"`
	}
	text, isErr := call(t, sess, "pm_context", nil)
	if isErr {
		t.Fatalf("pm_context error: %s", text)
	}
	mustUnmarshal(t, text, &out)
	if out.Attention.WaitingTotal != 1 || len(out.Attention.Waiting) != 1 || out.Attention.Waiting[0].TaskID != "t-7" || out.Attention.Waiting[0].Reason != "waiting for client" {
		t.Fatalf("attention = %+v", out.Attention)
	}
	if out.Attention.Waiting[0].AgeSeconds == nil {
		t.Fatal("age from status_changed must be known")
	}
	if _, ok := out.Attention.Counts["focus"]; !ok || len(out.Attention.NeedsMe) != 0 {
		t.Fatalf("attention = %+v", out.Attention)
	}

	text, isErr = call(t, sess, "pm_context", map[string]any{"project": "test"})
	if isErr {
		t.Fatalf("pm_context error: %s", text)
	}
	mustUnmarshal(t, text, &out)
	if out.Attention.WaitingTotal != 1 {
		t.Fatalf("project-scoped attention = %+v", out.Attention)
	}
}

// pm_delete_task's wire shape: lowercase keys like every other tool, plus the
// literal "deleted" the handler has always sent.
func TestE2EDeleteTaskAnswersLowercaseKeys(t *testing.T) {
	store, _ := setupMCPTestStore(t)
	sess := startMCP(t, store)
	text, isErr := call(t, sess, "pm_delete_task", map[string]any{"project": "test", "task_id": "t-1"})
	if isErr {
		t.Fatalf("delete_task: %s", text)
	}
	var got map[string]any
	mustUnmarshal(t, text, &got)
	if got["id"] != "t-1" || got["title"] != "Test Task" || got["deleted"] != "true" || len(got) != 3 {
		t.Errorf("result = %s", text)
	}
}
