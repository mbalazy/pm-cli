<!-- pm:agent-guide:start (short form, installed via `pm docs guide --short`; to refresh after an upgrade, delete this block and append again) -->
# Project Manager (`pm`)

Local task tracker for AI coding agents: tasks are markdown files with YAML frontmatter in `~/.claude/pm/<project>/`, driven through the `pm` MCP server (CLI fallback when the running MCP is stale: `pm context [project]`). This is the short form of the usage contract. The full one is `pm docs guide`: read its section before you first use journals, the timeline, the plan or the executor in a session. Read `pm docs authoring` before `pm_add_task`.

**Session start**: `pm_context` (it detects the project from cwd). Its `attention` block is the human's queue: open the session with the right question from it. A `waiting` row with no `waiting_for` is an alarm to fix, not a blank. Nothing else from pm at the start: a list goes through `pm_list_tasks` narrowed by `project`/`status`, and the week's plan through `pm_plan_list` only when the user asks about the plan.

**Reading a task**: `pm_get_task` returns every field whole, the whole Spec and the newest part of the Log (`body_omitted` counts the rest). Pass `body: "full"` only when you need an older Log entry.

**Act without being asked**:
- The user starts a new task, feature or bug: `pm_add_task`.
- The user is blocked on someone: `pm_update_task` with `status: "waiting"` and `waiting_for` naming who or what. Clear `waiting_for` (`""`) when the block lifts.
- Links, stack, path, `group` or `archived` of a project change: `pm_update_project`.
- Attach a session to a task: `pm_update_task` with `sessions: ["<uuid>"]` (`pm session-id` prints it inside `claude` only; another client shows its own session id).

**One fact, one place**:
- **Brief** (overwritten): the state now and the next step, ~1000 characters. Save it at checkpoints and before a session ends on a `doing` task, without asking.
- **Spec** (`spec`, between `<!-- spec:start/end -->`, rewritten whole): what holds - scope, decisions with rejected alternatives, the user's vetoes verbatim, dead ends, open questions, AC. No history.
- **Log** (`body_append`): one dated line that something happened, with a pointer. A decision goes into the Spec in the same call. Nothing changed = no write.
- **A file**, linked: outputs, measurements, reports.

`spec_note` = the Log is newer than the Spec: the newest entry wins, rewrite the Spec first. When a receipt asks to shorten the Log: read `body: "full"`, fold what still holds into the Spec, pass `spec` with `archive_log: true`.

**Working on a task**: read the brief and the Spec first, work on a feature branch, commit small and often, link `branch` and the commits at checkpoints, open no PR until the user says so. A parent is a tracker: its rollup is generated, never kept by hand; children carry `parent` and move `todo -> doing -> merged|pushed -> done`.

**Closing - a merged PR closes the task, everything else the user closes.** A PR merged into the base branch: save the final brief, move the task to `done` yourself and say so. A sub merged into an epic branch is not that event. A task with no PR: suggest done, never move it; on the user's "done", check the AC, save the final brief, then `pm_move_task`.

**Key rules**: task ids are always full (`app-3`, never `3`). Links merge, never drop. `branch`/`parent`/`brief`/`ac`/`waiting_for` are tri-state on update: omit = keep, `""` = clear. `pm_delete_task` is the one irreversible tool and takes the exact id. Statuses are per project; `archived` is always legal.

**Elsewhere** (rules in `pm docs guide`): journals (`pm_journal_*`, the dated record of a troublesome subsystem - read it before touching that subsystem), the timeline (`pm_timeline_*`, what happened TO the project plus dated state snapshots - read the latest state and every entry after it, never the state alone), the plan (`pm_plan_*`, intended work placed in windows of time, item by item, never inside a task; overdue items wait for the user's decision).
<!-- pm:agent-guide:end -->
