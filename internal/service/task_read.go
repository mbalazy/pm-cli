package service

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/mbalazy/pm-cli/internal/storage"
)

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// ListTasksInput is the argument set of pm_list_tasks.
type ListTasksInput struct {
	Project string `json:"project,omitempty" jsonschema:"Project slug or prefix (omit for all projects)"`
	Status  string `json:"status,omitempty" jsonschema:"Filter by status (e.g. todo, doing, done, archived)"`
	Parent  string `json:"parent,omitempty" jsonschema:"Only the subtasks of this tracker (its exact full id)"`
	Limit   int    `json:"limit,omitempty" jsonschema:"Max tasks to return, newest first (default 50, hard cap 200). The result reports total vs shown; raise limit (up to 200) or narrow with project/status to see more of a truncated result."`
}

// GetTaskInput is the argument set of pm_get_task.
type GetTaskInput struct {
	Project string `json:"project,omitempty" jsonschema:"Project slug or prefix. Optional when task_id is the exact full id."`
	TaskID  string `json:"task_id" jsonschema:"Task ID or search query"`
	Body    string `json:"body,omitempty" jsonschema:"How much of the body to return: tail (default) = the whole Spec plus the newest part of the Log (about 4000 characters, cut at a line start), spec = the Spec only, full = the whole body. body_omitted counts the characters left out; ask for full only when you need an older Log entry."`
}

// The body views of GetTask (GetTaskInput.Body).
const (
	BodyTail = "tail"
	BodySpec = "spec"
	BodyFull = "full"
)

// GetTaskLogTail is how many runes of the Log the tail view keeps.
const GetTaskLogTail = 4000

// ViewBody returns the part of body the view asks for and how many runes of
// it were left out. The Spec block is never cut: it is the task's current
// truth. tail keeps the newest GetTaskLogTail runes of the Log, started at a
// line boundary, behind a one-line marker naming what was omitted; a body
// with no Spec block is all Log. An unknown view is a *ValidationError.
func ViewBody(body, view string) (string, int, error) {
	switch view {
	case BodyFull:
		return body, 0, nil
	case BodySpec, BodyTail:
	default:
		return "", 0, &ValidationError{Err: fmt.Errorf("invalid body %q: want tail, spec or full", view)}
	}
	spec, log, _ := storage.SplitSpecLog(body)
	logRunes := []rune(log)
	if view == BodySpec {
		return spec, len(logRunes), nil
	}
	if len(logRunes) <= GetTaskLogTail {
		return body, 0, nil
	}
	tail := logRunes[len(logRunes)-GetTaskLogTail:]
	// Start at the next line so the first entry shown is not half a line;
	// a tail that is one long line keeps the rune cut.
	for i, r := range tail {
		if r == '\n' {
			tail = tail[i+1:]
			break
		}
	}
	for len(tail) > 0 && tail[0] == '\n' {
		tail = tail[1:]
	}
	omitted := len(logRunes) - len(tail)
	marker := fmt.Sprintf("… [%d earlier Log characters omitted - pm_get_task with body=full returns the whole Log]", omitted)
	out := marker + "\n\n" + string(tail)
	if spec != "" {
		out = spec + "\n\n" + out
	}
	return out, omitted, nil
}

// ListTasks lists tasks newest first under the output budget (DefaultListLimit,
// MaxListLimit), briefs compressed to one line. Archived tasks are excluded
// unless status=archived; a status outside the allowed set (the project's,
// or cross-project the union of every project's) is a *ValidationError.
func ListTasks(store storage.TaskStore, in ListTasksInput) (*ListTasksResult, error) {
	var tasks []*storage.Task
	var err error
	var allowedStatuses []storage.TaskStatus

	if in.Project != "" {
		slug, e := store.ResolveProject(in.Project)
		if e != nil {
			return nil, e
		}
		allowedStatuses = store.GetProjectStatuses(slug)
		tasks, err = store.GetTasks(slug)
	} else {
		// Cross-project: validate against the UNION of every project's
		// statuses + archived, matching how the board's ALL view counts them.
		allowedStatuses = store.GetAllStatuses()
		tasks, err = store.GetAllTasks()
	}
	if err != nil {
		return nil, err
	}

	var status storage.TaskStatus
	if in.Status != "" {
		// A typo'd status used to silently render an empty list; reject it
		// with the allowed set instead, like UpdateTask/MoveTask.
		status = storage.ParseStatus(in.Status)
		if status != storage.StatusArchived {
			if err := validation(storage.ValidateStatus(status, allowedStatuses)); err != nil {
				return nil, err
			}
		}
	}

	filtered := []TaskSummary{}
	for _, t := range tasks {
		if in.Parent != "" && !strings.EqualFold(t.Meta.Parent, in.Parent) {
			continue
		}
		if in.Status != "" {
			if t.Meta.Status != status {
				continue
			}
		} else if t.Meta.Status == storage.StatusArchived {
			continue
		}
		s := ToSummary(t)
		// One-line brief in listings; GetTask returns the full brief.
		s.Brief = storage.BriefLine(s.Brief)
		filtered = append(filtered, s)
	}

	sort.Slice(filtered, func(i, j int) bool {
		return filtered[i].Updated > filtered[j].Updated
	})

	limit := in.Limit
	capped := false
	if limit <= 0 {
		limit = DefaultListLimit
	} else if limit > MaxListLimit {
		limit = MaxListLimit
		capped = true
	}
	total := len(filtered)
	if total > limit {
		filtered = filtered[:limit]
	}
	result := &ListTasksResult{Tasks: filtered, Total: total, Shown: len(filtered)}
	switch {
	case capped && result.Shown < total:
		result.Note = fmt.Sprintf("%d of %d tasks shown (newest first) - limit capped at %d, narrow with project/status", result.Shown, total, MaxListLimit)
	case capped:
		result.Note = fmt.Sprintf("all %d tasks shown; limit capped at %d", total, MaxListLimit)
	case result.Shown < total:
		result.Note = fmt.Sprintf("%d of %d tasks shown (newest first) - narrow with project/status or raise limit", result.Shown, total)
	}
	return result, nil
}

// GetTask resolves in.TaskID fuzzily (exact ID, ID prefix, title substring)
// and returns the task with the body view in.Body asks for (default tail:
// the Spec plus the newest part of the Log). Every field but the body is
// always whole; body=full is the unbounded read.
func GetTask(store storage.TaskStore, in GetTaskInput) (*TaskDetail, error) {
	view := in.Body
	if view == "" {
		view = BodyTail
	}
	// Validate the view before the lookup, so a bad value is reported as
	// such even when the task id is wrong too.
	if _, _, err := ViewBody("", view); err != nil {
		return nil, err
	}
	slug, err := resolveTaskProject(store, in.Project, in.TaskID)
	if err != nil {
		return nil, err
	}
	task, err := store.FindTask(slug, in.TaskID)
	if err != nil {
		return nil, err
	}
	d := ToDetail(task)
	d.Body, d.BodyOmitted, _ = ViewBody(task.Body, view)
	if behind := task.SpecBehind(); behind != "" {
		d.SpecNote = behind + ": where one disagrees with the Spec or the brief, the newest entry wins - rewrite the Spec to match before building on it"
	}
	if p := storage.LogArchivePath(store.ProjectDir(slug), task.Meta.ID); fileExists(p) {
		d.LogArchive = p
	}
	return &d, nil
}
