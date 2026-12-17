package service

import (
	"fmt"
	"strings"

	"github.com/mbalazy/pm-cli/internal/storage"
)

// TaskReceipt is what the MCP add/update tools answer: which task was
// written and its state fields, never the text. They used to answer the
// whole TaskDetail, so a one-paragraph Log append cost the calling session
// the entire task: over seven weeks of transcripts (2026-12) the echoes were
// two thirds of every character pm returned, and a large task's echo blew
// the client's result cap, which made a SUCCESSFUL write read as an error.
// The caller just sent the text; the *_chars sizes are enough to confirm it
// landed, and GetTask has the rest.
type TaskReceipt struct {
	ID            string   `json:"id"`
	Title         string   `json:"title"`
	Status        string   `json:"status"`
	Project       string   `json:"project"`
	Updated       string   `json:"updated"`
	StatusChanged string   `json:"status_changed,omitempty"`
	WaitingFor    string   `json:"waiting_for,omitempty"`
	Branch        string   `json:"branch,omitempty"`
	Parent        string   `json:"parent,omitempty"`
	Order         int      `json:"order,omitempty"`
	DependsOn     []string `json:"depends_on,omitempty"`
	Mode          string   `json:"mode,omitempty"`
	Model         string   `json:"model,omitempty"`
	EpicMode      string   `json:"epic_mode,omitempty"`
	FinishMode    string   `json:"finish_mode,omitempty"`
	Runtime       string   `json:"runtime,omitempty"`
	SessionCount  int      `json:"session_count"`
	// Sizes in characters of the three text zones as they now stand.
	BriefChars int `json:"brief_chars"`
	SpecChars  int `json:"spec_chars"`
	LogChars   int `json:"log_chars"`
	// Note asks for the upkeep the write made due: a Spec the Log has left
	// behind, a Log long enough to archive.
	Note string `json:"note,omitempty"`
}

// LogArchiveAt is the Log size, in characters, from which a receipt asks for
// archive_log. A typical Log is under 3k; past this one nobody reads it.
const LogArchiveAt = 15_000

// ToReceipt reduces a written task to its receipt.
func ToReceipt(t *storage.Task) TaskReceipt {
	spec, log, _ := storage.SplitSpecLog(t.Body)
	var notes []string
	if behind := t.SpecBehind(); behind != "" {
		notes = append(notes, behind+" - if one of them changed a decision, rewrite the Spec")
	}
	if n := len([]rune(log)); n > LogArchiveAt {
		notes = append(notes, fmt.Sprintf("the Log is %d characters: at the next checkpoint read body=full, fold what still holds into the Spec and pass spec with archive_log=true", n))
	}
	return TaskReceipt{
		Note:          strings.Join(notes, "; "),
		ID:            t.Meta.ID,
		Title:         t.Meta.Title,
		Status:        string(t.Meta.Status),
		Project:       t.Project,
		Updated:       t.Meta.Updated,
		StatusChanged: t.Meta.StatusChanged,
		WaitingFor:    t.Meta.WaitingFor,
		Branch:        t.Meta.Branch,
		Parent:        t.Meta.Parent,
		Order:         t.Meta.Order,
		DependsOn:     t.Meta.DependsOn,
		Mode:          t.Meta.Mode,
		Model:         t.Meta.Model,
		EpicMode:      t.Meta.EpicMode,
		FinishMode:    t.Meta.FinishMode,
		Runtime:       t.Meta.Runtime,
		SessionCount:  len(t.Meta.Sessions),
		BriefChars:    len([]rune(t.Meta.Brief)),
		SpecChars:     len([]rune(spec)),
		LogChars:      len([]rune(log)),
	}
}

// resolveTaskProject is ResolveProject for a call that names a task: with
// project given it is exactly that; without it, a FULL task id names its
// project by itself. Only the exact id counts - a prefix or a title searched
// across every project could write to the wrong client's task.
func resolveTaskProject(store storage.TaskStore, project, taskID string) (string, error) {
	if project != "" {
		return store.ResolveProject(project)
	}
	slugs, err := store.ListProjects()
	if err != nil {
		return "", err
	}
	var hits []string
	for _, slug := range slugs {
		if _, err := store.FindTaskExact(slug, taskID); err == nil {
			hits = append(hits, slug)
		}
	}
	switch len(hits) {
	case 1:
		return hits[0], nil
	case 0:
		return "", fmt.Errorf("%w: %q - without project only an exact full task id is accepted; pass project to search by prefix or title", storage.ErrTaskNotFound, taskID)
	default:
		return "", fmt.Errorf("%w: %q exists in %s - pass project", storage.ErrAmbiguousTask, taskID, strings.Join(hits, ", "))
	}
}
