package service

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/mbalazy/pm-cli/internal/storage"
)

// AgentContextBudget is the hard size, in bytes of JSON, AgentContext fits
// its answer into. Context itself had only a test fixture as its bound, and
// real stores outgrew the fixture: in 2026-12 the cross-project answer was
// 52k and the largest project's 66k, and the client refused the former - the
// session started on a truncated preview. The bound is enforced at run time
// for that reason: a store grows, a fixture does not.
const AgentContextBudget = 25_000

// noteReserve is the room kept for the note that names the cuts, which is
// written after the last measurement.
const noteReserve = 600

// agentIdleAfter is when a doing task stops being shown whole first.
const agentIdleAfter = 14 * 24 * time.Hour

// AgentContext is Context cut for a session's window: what is in progress in
// full, everything else as counts with a note naming the call that has it.
// The cockpit renders whole rollups, so /api/context stays on Context.
func AgentContext(store storage.TaskStore, in ContextInput) (any, error) {
	v, err := Context(store, in)
	if err != nil {
		return nil, err
	}
	switch c := v.(type) {
	case *ProjectContextResult:
		fitProjectContext(c, AgentContextBudget, time.Now())
	case *CrossProjectContextResult:
		fitCrossContext(c, AgentContextBudget, time.Now())
	}
	return v, nil
}

func jsonSize(v any) int {
	data, err := json.Marshal(v)
	if err != nil {
		return 0 // the encoder downstream reports it
	}
	return len(data)
}

// isIdle reports a task untouched for agentIdleAfter; an unreadable stamp is
// not evidence of idleness.
func isIdle(updated string, now time.Time) bool {
	t, ok := storage.ParseStamp(updated)
	return ok && now.Sub(t) >= agentIdleAfter
}

func addNote(note *string, s string) {
	if *note != "" {
		*note += "; "
	}
	*note += s
}

// slimAttention drops the raw waiting_for where the row's reason already
// spells it out.
func slimAttention(a *AttentionDigest) {
	if a == nil {
		return
	}
	for i, r := range a.Waiting {
		if r.WaitingFor != "" && strings.Contains(r.Reason, r.WaitingFor) {
			a.Waiting[i].WaitingFor = ""
		}
	}
}

// capAttention is the last-resort cut of the queue's rows.
func capAttention(a *AttentionDigest, rows, reason int) bool {
	if a == nil {
		return false
	}
	cut := false
	for _, list := range []*[]storage.AttentionRow{&a.NeedsMe, &a.Waiting, &a.StuckProjects} {
		if len(*list) > rows {
			*list, cut = (*list)[:rows], true
		}
		for i := range *list {
			if r := clip((*list)[i].Reason, reason); r != (*list)[i].Reason {
				(*list)[i].Reason, cut = r, true
			}
			if w := clip((*list)[i].WaitingFor, reason); w != (*list)[i].WaitingFor {
				(*list)[i].WaitingFor, cut = w, true
			}
		}
	}
	return cut
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// activeChildren keeps the children someone is on (doing / waiting); a
// tracker with none of those shows its first open child - the next one up.
func activeChildren(kids []storage.TrackerChild) []storage.TrackerChild {
	var out []storage.TrackerChild
	for _, k := range kids {
		if k.Status == string(storage.StatusDoing) || k.Status == string(storage.StatusWaiting) {
			out = append(out, k)
		}
	}
	if len(out) == 0 && len(kids) > 0 {
		out = kids[:1:1]
	}
	return out
}

const agentTrackersNote = "open trackers only, each with its children in progress (doing / waiting), else the next open one; every child is counted in progress - pm_list_tasks with parent=<tracker id> lists them"

func fitProjectContext(c *ProjectContextResult, budget int, now time.Time) {
	// Always: the parts that repeat something or that nobody is on.
	for i := range c.DoingTasks {
		if c.DoingTasks[i].Brief != "" {
			c.DoingTasks[i].Body = "" // the brief IS the cold start; the body is one pm_get_task away
		}
	}
	finished := 0
	open := []storage.Tracker{}
	for _, tr := range c.Trackers {
		if tr.ChildrenOmitted {
			finished++
			continue
		}
		tr.Children = activeChildren(tr.Children)
		open = append(open, tr)
	}
	c.Trackers = open
	if len(open) > 0 {
		c.TrackersNote = agentTrackersNote
	}
	if finished > 0 {
		addNote(&c.TrackersNote, fmt.Sprintf("%d finished trackers left out", finished))
	}
	if c.Timeline != nil && c.Timeline.Verification != nil {
		// The same lines stand in the state above, dates included.
		v := *c.Timeline.Verification
		v.RecheckLines = []storage.StateLine{}
		c.Timeline.Verification = &v
	}
	slimAttention(c.Attention)

	over := func() bool { return jsonSize(c) > budget-noteReserve }
	var cut []string
	compress := func(i int) bool {
		d := &c.DoingTasks[i]
		line := storage.BriefLine(d.Brief)
		if d.Body == "" && d.Links == nil && d.AC == "" && line == d.Brief {
			return false
		}
		d.Brief, d.Body, d.AC, d.Links, d.Tags, d.Sessions = line, "", "", nil, nil, nil
		return true
	}

	// Then, only while it does not fit, from what a session misses least.
	// DoingTasks is newest first, so the cuts start at the end.
	n := 0
	for i := len(c.DoingTasks) - 1; i >= 0 && over(); i-- {
		if isIdle(c.DoingTasks[i].Updated, now) && compress(i) {
			n++
		}
	}
	if over() {
		for i := range c.Trackers {
			for k := range c.Trackers[i].Children {
				c.Trackers[i].Children[k].BriefLine = ""
			}
		}
	}
	if over() && c.Timeline != nil && len(c.Timeline.Since) > 5 {
		drop := len(c.Timeline.Since) - 5
		c.Timeline.Since = c.Timeline.Since[drop:]
		c.Timeline.SinceOmitted += drop
		cut = append(cut, fmt.Sprintf("the %d oldest timeline entries after the state (pm_timeline_list)", drop))
	}
	for i := len(c.DoingTasks) - 1; i >= 1 && over(); i-- {
		if compress(i) {
			n++
		}
	}
	if over() {
		dropped := 0
		for i := range c.Trackers {
			var kept []storage.TrackerChild
			for _, k := range c.Trackers[i].Children {
				if !isIdle(k.Updated, now) {
					kept = append(kept, k)
				}
			}
			dropped += len(c.Trackers[i].Children) - len(kept)
			c.Trackers[i].Children = kept
		}
		if dropped > 0 {
			cut = append(cut, fmt.Sprintf("%d tracker children untouched for 14+ days", dropped))
		}
	}
	if over() {
		if notes := clip(c.Project.Notes, 1500); notes != c.Project.Notes {
			c.Project.Notes = notes
			cut = append(cut, "project notes past 1500 characters (whole in project.yaml)")
		}
	}
	if over() {
		for i := range c.Trackers {
			c.Trackers[i].Children, c.Trackers[i].ChildrenOmitted = nil, true
			c.Trackers[i].BriefLine = ""
		}
		cut = append(cut, "every tracker child")
	}
	if over() && c.Timeline != nil {
		for i := range c.Timeline.Since {
			c.Timeline.Since[i].Text = clip(c.Timeline.Since[i].Text, 300)
		}
		if c.Timeline.State != nil {
			st := *c.Timeline.State
			st.Text = clip(st.Text, 3000)
			c.Timeline.State = &st
		}
		cut = append(cut, "long timeline texts")
	}
	if over() && capAttention(c.Attention, 5, 200) {
		cut = append(cut, "attention rows past 5")
	}
	if over() && len(c.DoingTasks) > 0 && compress(0) {
		n++
	}
	if over() && (len(c.DoingTasks) > 10 || len(c.Trackers) > 10) {
		cut = append(cut, fmt.Sprintf("doing tasks and trackers past 10 (of %d and %d)", len(c.DoingTasks), len(c.Trackers)))
		c.DoingTasks = c.DoingTasks[:min(10, len(c.DoingTasks))]
		c.Trackers = c.Trackers[:min(10, len(c.Trackers))]
	}
	if n > 0 {
		cut = append([]string{fmt.Sprintf("%d doing tasks to one line (pm_get_task has the brief)", n)}, cut...)
	}
	if len(cut) > 0 {
		addNote(&c.Note, "cut to fit: "+strings.Join(cut, ", "))
	}
}

func fitCrossContext(c *CrossProjectContextResult, budget int, now time.Time) {
	for p := range c.Projects {
		for i := range c.Projects[p].DoingTasks {
			d := &c.Projects[p].DoingTasks[i]
			d.Links, d.Tags, d.AC, d.Branch, d.Project = nil, nil, "", "", ""
		}
	}
	slimAttention(c.Attention)

	over := func() bool { return jsonSize(c) > budget-noteReserve }
	var cut []string
	// trim drops the doing rows keep refuses, newest first preserved.
	trim := func(keep func(i int, t TaskSummary) bool) int {
		n := 0
		for p := range c.Projects {
			ps := &c.Projects[p]
			var kept []TaskSummary
			for i, t := range ps.DoingTasks {
				if keep(i, t) {
					kept = append(kept, t)
				}
			}
			d := len(ps.DoingTasks) - len(kept)
			ps.DoingTasks, ps.DoingOmitted = kept, ps.DoingOmitted+d
			n += d
		}
		return n
	}

	if over() {
		if n := trim(func(_ int, t TaskSummary) bool { return !isIdle(t.Updated, now) }); n > 0 {
			cut = append(cut, fmt.Sprintf("%d doing tasks untouched for 14+ days", n))
		}
	}
	if over() {
		for p := range c.Projects {
			for i := range c.Projects[p].Trackers {
				c.Projects[p].Trackers[i].BriefLine = ""
			}
		}
		cut = append(cut, "tracker briefs")
	}
	if over() {
		for p := range c.Projects {
			c.Projects[p].Trackers = nil
		}
		c.TrackersNote = ""
		cut = append(cut, "trackers")
	}
	if over() {
		if n := trim(func(i int, _ TaskSummary) bool { return i < 3 }); n > 0 {
			cut = append(cut, fmt.Sprintf("%d doing tasks past the newest 3 of a project", n))
		}
	}
	if over() && capAttention(c.Attention, 5, 200) {
		cut = append(cut, "attention rows past 5")
	}
	if over() {
		trim(func(int, TaskSummary) bool { return false })
		for p := range c.Projects {
			c.Projects[p].TimelineState = ""
		}
		cut = append(cut, "every doing task and timeline line")
	}
	if len(cut) > 0 {
		addNote(&c.Note, "cut to fit: "+strings.Join(cut, ", ")+" - pm_context with project has them")
	}
}
