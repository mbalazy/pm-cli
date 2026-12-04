package cmd

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/mbalazy/pm-cli/internal/exitcode"
	"github.com/mbalazy/pm-cli/internal/service"
	"github.com/mbalazy/pm-cli/internal/storage"
)

func runPlanCmd(t *testing.T, store storage.TaskStore, args ...string) (string, error) {
	t.Helper()
	cmd := newPlanCmd(store)
	var out strings.Builder
	cmd.SetArgs(append([]string{}, args...))
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true
	err := cmd.Execute()
	return out.String(), err
}

func mustPlan(t *testing.T, store storage.TaskStore, args ...string) string {
	t.Helper()
	out, err := runPlanCmd(t, store, args...)
	if err != nil {
		t.Fatalf("pm plan %v: %v\n%s", args, err, out)
	}
	return out
}

func TestPlanCLI(t *testing.T) {
	store, slug := tempStore(t)
	addTask(t, store, slug, storage.TaskMeta{ID: "proj-1", Title: "Alert detail screen", Status: storage.StatusDoing}, "")

	out := mustPlan(t, store, "add", "-p", slug, "review", "ACME-253", "--when", "today", "--ref", "ACME-253")
	mustContain(t, out, "added proj:p1  review ACME-253")
	mustPlan(t, store, "add", "-p", slug, "--task", "proj-1")
	mustPlan(t, store, "add", "-p", slug, "left over", "--when", "2020-W10")
	mustPlan(t, store, "add", "-p", slug, "someday", "--when", "later")

	// The matrix: heading, the overdue block, the task's title, a mark.
	out = mustPlan(t, store, slug)
	for _, want := range []string{"Plan · proj · week", "From earlier weeks (1)", "left over", "Alert detail screen [proj-1]", "review ACME-253", "●", "open this week 2 · today 1"} {
		mustContain(t, out, want)
	}
	// --all draws the same items under "all projects".
	mustContain(t, mustPlan(t, store, "--all"), "Plan · all projects · week")

	// --today lists today's open items, addressed.
	out = mustPlan(t, store, "-p", slug, "--today")
	mustContain(t, out, "proj:p1  review ACME-253")
	mustContain(t, out, "1 open from earlier weeks")

	// --json is the pm_plan_list shape and nothing else.
	var res service.PlanListResult
	if err := json.Unmarshal([]byte(mustPlan(t, store, slug, "--json")), &res); err != nil {
		t.Fatalf("--json: %v", err)
	}
	if res.Project != slug || len(res.Rows) != 2 || len(res.Overdue) != 1 || len(res.Later) != 1 {
		t.Errorf("--json: %+v", res)
	}

	// Move the overdue item, by its full address and without -p.
	mustContain(t, mustPlan(t, store, "move", "proj:p3", "next"), "moved proj:p3")
	mustContain(t, mustPlan(t, store, "done", "-p", slug, "p1"), "done proj:p1")
	mustContain(t, mustPlan(t, store, "drop", "proj:p4"), "dropped proj:p4")
	mustContain(t, mustPlan(t, store, "reopen", "proj:p4"), "reopened proj:p4")
	mustContain(t, mustPlan(t, store, "edit", "proj:p4", "--text", "one day", "--ref", "ACME-9"), "changed proj:p4  one day")
	mustContain(t, mustPlan(t, store, "rm", "proj:p4"), "removed proj:p4")

	out = mustPlan(t, store, slug)
	if strings.Contains(out, "From earlier weeks") || strings.Contains(out, "one day") {
		t.Errorf("after move + rm:\n%s", out)
	}
	mustContain(t, out, "✓")
}

func TestPlanCLIWindows(t *testing.T) {
	store, slug := tempStore(t)
	mustContain(t, mustPlan(t, store, "window", "-p", slug), "plans in calendar weeks")
	mustPlan(t, store, "window", "set", "-p", slug, "Sprint 27", "2020-01-06", "2099-12-31")
	mustContain(t, mustPlan(t, store, "window", "-p", slug), "2020-01-06  2099-12-31  Sprint 27")
	mustPlan(t, store, "add", "-p", slug, "screens", "--when", "@sprint 27")
	out := mustPlan(t, store, slug)
	mustContain(t, out, "proj · Sprint 27 (6.1-31.12)")
	mustContain(t, out, "open this week 1")
	mustPlan(t, store, "window", "rm", "-p", slug, "Sprint 27")
	mustContain(t, mustPlan(t, store, slug), "open this week 0 · today 0 · done 0 · later 1")
}

func TestPlanCLIErrors(t *testing.T) {
	store, slug := tempStore(t)
	cases := []struct {
		name string
		args []string
		code int
	}{
		{"unknown project", []string{"nope"}, exitcode.NotFound},
		{"unknown item", []string{"done", slug + ":p9"}, exitcode.NotFound},
		{"bad window", []string{"add", "-p", slug, "x", "--when", "whenever"}, exitcode.Usage},
		{"no text", []string{"add", "-p", slug}, exitcode.Usage},
		{"date on a week", []string{"add", "-p", slug, "demo", "--date", "--when", "week"}, exitcode.Usage},
		{"edit with nothing", []string{"edit", slug + ":p1"}, exitcode.Usage},
		{"window ending first", []string{"window", "set", "-p", slug, "x", "2026-02-01", "2026-01-01"}, exitcode.Usage},
		{"unknown window", []string{"window", "rm", "-p", slug, "x"}, exitcode.NotFound},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, err := runPlanCmd(t, store, c.args...)
			if err == nil {
				t.Fatalf("want an error, got:\n%s", out)
			}
			if got := ExitCode(err); got != c.code {
				t.Errorf("exit code %d, want %d (%v)", got, c.code, err)
			}
			var coded *exitcode.CodedError
			_ = errors.As(err, &coded)
		})
	}
}
