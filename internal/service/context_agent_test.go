package service

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mbalazy/pm-cli/internal/storage"
)

func TestAgentContextFitsTheBudget(t *testing.T) {
	store := &storage.Store{Root: t.TempDir()}
	big := seedBudgetFixture(t, store)
	for _, tc := range []struct {
		name string
		in   ContextInput
	}{{"cross-project", ContextInput{}}, {"project-scoped", ContextInput{Project: big}}} {
		t.Run(tc.name, func(t *testing.T) {
			full, err := Context(store, tc.in)
			if err != nil {
				t.Fatal(err)
			}
			got, err := AgentContext(store, tc.in)
			if err != nil {
				t.Fatal(err)
			}
			n := measureJSON(t, got)
			t.Logf("%d -> %d bytes (budget %d)", measureJSON(t, full), n, AgentContextBudget)
			if n > AgentContextBudget {
				t.Errorf("agent context = %d bytes, over the %d budget", n, AgentContextBudget)
			}
			note := ""
			switch c := got.(type) {
			case *ProjectContextResult:
				note = c.Note
			case *CrossProjectContextResult:
				note = c.Note
			}
			if !strings.Contains(note, "cut to fit") {
				t.Errorf("a cut must be named, note = %q", note)
			}
		})
	}
}

// The order of the cuts: what is being worked on outlives what is idle.
func TestAgentContextKeepsWhatIsInProgress(t *testing.T) {
	now := time.Now()
	fresh, idle := now.Format(time.RFC3339), now.Add(-20*24*time.Hour).Format(time.RFC3339)
	brief := strings.Repeat("a fact worth keeping. ", 200)
	mk := func(id, updated string) TaskDetail {
		return TaskDetail{TaskSummary: TaskSummary{ID: id, Brief: brief, Updated: updated}, Body: "body"}
	}
	c := &ProjectContextResult{DoingTasks: []TaskDetail{mk("a-1", fresh), mk("a-2", fresh)}}
	for i := 3; i < 12; i++ {
		c.DoingTasks = append(c.DoingTasks, mk(fmt.Sprintf("a-%d", i), idle))
	}
	c.Trackers = []storage.Tracker{{ID: "a-20", Children: []storage.TrackerChild{
		{ID: "a-20-1", Status: "todo", Updated: fresh}, {ID: "a-20-2", Status: "doing", Updated: fresh}}},
		{ID: "a-30", ChildrenOmitted: true}}
	fitProjectContext(c, AgentContextBudget, now)
	for _, d := range c.DoingTasks[:2] {
		if d.Brief != brief {
			t.Errorf("%s is in progress, its brief must stay whole", d.ID)
		}
	}
	if last := c.DoingTasks[len(c.DoingTasks)-1]; last.Brief == brief {
		t.Errorf("%s is idle, its brief must be the first to go", last.ID)
	}
	if len(c.Trackers) != 1 || len(c.Trackers[0].Children) != 1 || c.Trackers[0].Children[0].ID != "a-20-2" {
		t.Errorf("trackers = %+v, want the open one with its doing child", c.Trackers)
	}
}

func TestAgentContextLeavesASmallProjectAlone(t *testing.T) {
	c := &ProjectContextResult{DoingTasks: []TaskDetail{
		{TaskSummary: TaskSummary{ID: "a-1", Brief: "brief", Links: map[string]string{"pr": "x"}}, Body: "body"},
		{TaskSummary: TaskSummary{ID: "a-2"}, Body: "body"},
	}}
	fitProjectContext(c, AgentContextBudget, time.Now())
	if c.Note != "" || c.DoingTasks[0].Brief != "brief" || c.DoingTasks[0].Links == nil {
		t.Errorf("nothing to cut, got note %q and %+v", c.Note, c.DoingTasks[0])
	}
	if c.DoingTasks[0].Body != "" || c.DoingTasks[1].Body != "body" {
		t.Errorf("the body stays only where there is no brief: %+v", c.DoingTasks)
	}
}

func seedTask(t *testing.T, store *storage.Store, slug, id, parent string) {
	t.Helper()
	dir := filepath.Join(store.Root, slug)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := storage.WriteProject(filepath.Join(dir, "project.yaml"), &storage.Project{Name: slug}); err != nil {
		t.Fatal(err)
	}
	task := storage.NewTask(id, "Shared title "+id, slug)
	task.Meta.Parent = parent
	task.FilePath = filepath.Join(dir, id+".md")
	if err := storage.WriteTask(task); err != nil {
		t.Fatal(err)
	}
}

func TestProjectFromFullTaskID(t *testing.T) {
	store := &storage.Store{Root: t.TempDir()}
	seedTask(t, store, "acme", "acme-1", "")
	seedTask(t, store, "acme", "acme-1-1", "acme-1")
	seedTask(t, store, "orbit", "orbit-7", "")
	seedTask(t, store, "orbit", "dup-1", "")
	seedTask(t, store, "vega", "dup-1", "")

	for _, tc := range []struct {
		id, want string
		err      error
	}{
		{id: "orbit-7", want: "orbit"},
		{id: "ACME-1", want: "acme"},
		{id: "orbit", err: storage.ErrTaskNotFound},              // a prefix
		{id: "Shared title orbit", err: storage.ErrTaskNotFound}, // a title
		{id: "dup-1", err: storage.ErrAmbiguousTask},
		{id: "", err: storage.ErrTaskNotFound},
	} {
		t.Run("id "+tc.id, func(t *testing.T) {
			got, err := GetTask(store, GetTaskInput{TaskID: tc.id})
			if tc.err != nil {
				if !errors.Is(err, tc.err) {
					t.Fatalf("err = %v, want %v", err, tc.err)
				}
				return
			}
			if err != nil || got.Project != tc.want {
				t.Fatalf("project = %+v, err %v, want %s", got, err, tc.want)
			}
		})
	}

	if u, err := UpdateTask(store, UpdateTaskInput{TaskID: "orbit-7", BodyAppend: "note"}); err != nil || u.Project != "orbit" {
		t.Errorf("update without project: %+v, %v", u, err)
	}
	if l, err := ListTasks(store, ListTasksInput{Parent: "acme-1"}); err != nil || l.Total != 1 || l.Tasks[0].ID != "acme-1-1" {
		t.Errorf("list by parent: %+v, %v", l, err)
	}
}

func TestMoveTaskAcceptsStatus(t *testing.T) {
	store := &storage.Store{Root: t.TempDir()}
	seedTask(t, store, "acme", "acme-1", "")
	if r, err := MoveTask(store, MoveTaskInput{TaskID: "acme-1", Status: "doing"}); err != nil || r.NewStatus != "doing" {
		t.Fatalf("status alias: %+v, %v", r, err)
	}
	if r, err := MoveTask(store, MoveTaskInput{TaskID: "acme-1", NewStatus: "done"}); err != nil || r.NewStatus != "done" {
		t.Fatalf("new_status: %+v, %v", r, err)
	}
	for _, in := range []MoveTaskInput{{TaskID: "acme-1"}, {TaskID: "acme-1", NewStatus: "todo", Status: "doing"}} {
		var v *ValidationError
		if _, err := MoveTask(store, in); !errors.As(err, &v) {
			t.Errorf("%+v: err = %v, want a validation error", in, err)
		}
	}
}
