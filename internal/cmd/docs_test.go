package cmd

import (
	"bytes"
	"strings"
	"testing"
)

// runDocs executes `pm docs <topic>` against a buffer and returns the output.
func runDocs(t *testing.T, topic string, flags ...string) string {
	t.Helper()
	root := NewRootCmd()
	var buf bytes.Buffer
	root.SetOut(&buf)
	root.SetErr(&buf)
	root.SetArgs(append([]string{"docs", topic}, flags...))
	if err := root.Execute(); err != nil {
		t.Fatalf("pm docs %s %v: %v", topic, flags, err)
	}
	return buf.String()
}

func TestDocsGuidePrintsInstallableGuide(t *testing.T) {
	out := runDocs(t, "guide")
	// The guide must be an appendable instructions block (CLAUDE.md, AGENTS.md):
	// refresh tooling keys on the markers, and the content must carry the core
	// contract.
	for _, want := range []string{
		"<!-- pm:agent-guide:start",
		"<!-- pm:agent-guide:end -->",
		"pm_context",
		"**One fact, one place**",
		"`archive_log: true`",
		"a merged PR closes the task, everything else the user closes",
		"pm docs authoring",
		"**Timeline** (`pm_timeline_list` / `pm_timeline_add`",
		"never the state alone",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("pm docs guide output missing %q", want)
		}
	}
	// The block is one text for every client: nothing in it may name Claude
	// Code as the reader, or a Codex user installs a guide that talks past them.
	if strings.Contains(out, "Claude Code") {
		t.Errorf("pm docs guide names Claude Code; the guide is client-neutral")
	}
}

// `pm docs claude` was the only name until 0.67.0 and is installed in users'
// shell history and CLAUDE.md refresh notes; it stays as an alias that prints
// the same bytes.
func TestDocsClaudeIsAnAliasOfGuide(t *testing.T) {
	if got, want := runDocs(t, "claude"), runDocs(t, "guide"); got != want {
		t.Errorf("pm docs claude and pm docs guide differ")
	}
}

func TestDocsAuthoringPrintsRules(t *testing.T) {
	out := runDocs(t, "authoring")
	for _, want := range []string{"ONLY VERIFIED FACTS", "pm_add_task", "EXCLUDED: X, because Y"} {
		if !strings.Contains(out, want) {
			t.Errorf("pm docs authoring output missing %q", want)
		}
	}
}

// The short form is what an instructions file loaded into every request
// takes: the same markers (so the refresh step is unchanged), the rules an
// agent needs every turn, a pointer to the full guide for the rest - and a
// size ratchet, because the point of it is what it does not carry.
func TestDocsGuideShort(t *testing.T) {
	out := runDocs(t, "guide", "--short")
	for _, want := range []string{
		"<!-- pm:agent-guide:start",
		"<!-- pm:agent-guide:end -->",
		"pm_context",
		"`attention` block",
		"waiting_for",
		"**One fact, one place**",
		"**Brief**",
		"spec:start/end",
		"archive_log: true",
		"a merged PR closes the task, everything else the user closes",
		"body: \"full\"",
		"pm docs guide",
		"pm docs authoring",
		"never the state alone",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("pm docs guide --short output missing %q", want)
		}
	}
	if strings.Contains(out, "Claude Code") {
		t.Errorf("the short guide names Claude Code; the guide is client-neutral")
	}
	const maxShort = 4500
	if len(out) > maxShort {
		t.Errorf("short guide is %d bytes, over the %d budget - cut it, or move the rule to the full guide", len(out), maxShort)
	}
	if full := runDocs(t, "guide"); len(out)*3 > len(full) {
		t.Errorf("short guide (%d) is not under a third of the full one (%d)", len(out), len(full))
	}
	if got := runDocs(t, "claude", "--short"); got != out {
		t.Errorf("pm docs claude --short and pm docs guide --short differ")
	}
}
