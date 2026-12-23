# Changelog

One line per release, newest first. The version lives in the Makefile
(`VERSION`) and is stamped into the binary through ldflags, so every entry
below is a commit that changed that line. `git log -L 1,1:Makefile` prints
that line's history, with one catch: it does not diff merge commits, and
0.61.0 came in on one, so that output never shows it being set - `git show
5e3dec2:Makefile` does.

Tags exist from v0.65.0 on, and versions promise each other nothing. The only
promise is that your task files stay readable, because they are markdown.

## 0.77.0 - 2026-12-21

The board's new-window launches work in Tern: in a Tern pane every variant
that opened a tmux window (a session, a worktree, a resume, a fork, an
executor run, the acceptance that may drive the simulator) opens a named
Tern tab in the board's own session instead.

The project picker scrolls with the cursor: its list was cut at a fixed
height, so on a longer one the cursor left the screen (0.77.1).

## 0.76.0 - 2026-12-17

A task says when its Spec can no longer be trusted: pm stamps each rewrite
and counts the Log entries after it, and from three up a read, a write
receipt, `pm show` and the board warn that the newest entry wins.
`archive_log` on `pm_update_task` shortens a long Log by moving all but its
newest part, and the Spec that call replaced, to `.log-archive/<task-id>.md`; it requires a rewritten `spec` in
the same call, because old entries hold decisions written nowhere else. The
agent guide has one rule for what goes into the brief, the Spec, the Log and
a linked file, with sizes.

The cockpit's solo launcher asks for auto mode when the project's Claude
config dir carries managed settings that disable bypass: the bypass flag was
ignored there and the skill's preflight refused the shift (0.76.1).

The files a solo shift writes next to its state file (`-details.md`,
`-retro.md`) are no longer read as shifts: each one showed up as an open
shift that never closes (0.76.2).

## 0.75.0 - 2026-12-17

What pm puts into a session, cut where the measurements pointed.
`pm_update_task` and `pm_add_task` answer a short receipt (id, state fields,
text sizes) instead of the whole task: over seven weeks those echoes were two
thirds of everything the tools returned. `pm_context` now fits 25 000 bytes
whatever the store holds: the work in progress stays whole, finished trackers
and children nobody is on become counts, idle tasks shrink first, and `note`
names every cut (the cockpit and `pm context` still get the full rollup).
`project` is optional wherever a tool reads, updates or moves a task by its
exact full id, `pm_move_task` takes `status` as well as `new_status`, and
`pm_list_tasks` can list one tracker's subtasks with `parent`.

The cockpit's event stream subscribes before it answers, so a change made the
moment a page connects is no longer lost (0.75.1).

## 0.74.0 - 2026-12-12

`pm_get_task` no longer returns a whole long Log by default: every field
and the Spec come back whole, the Log only its newest 4000 characters from
a line start, and `body_omitted` says how much was left out. `body: "full"`
is the old read, `body: "spec"` drops the Log; the cockpit still shows the
whole task. `pm docs guide --short` prints the agent guide cut to the rules
an agent needs every turn, about a quarter of the full block, for an
instructions file every request pays for.

## 0.73.0 - 2026-12-04

A plan item can take several days in a row: `when` accepts `<day>..<day>`
(`mon..wed`, `2026-12-07..2026-12-09`), and the matrix draws its mark on
each day, joined by a line - in the terminal, the board and the cockpit. In
the board's plan view `>` / `<` make an item a day longer / shorter, `h`/`l`
move a several-day item whole, `o` opens the task an item stands for, and
the highlight of the selected row runs through its cells. A legend under
every matrix names the marks.

## 0.72.0 - 2026-12-04

The plan: what is intended, in windows of time, next to tasks (what the
work is) and the timeline (what happened). A plan item is one line - a
ticket, a merge request, a meeting, a pm task - standing on a day, a week, a
month, a named window or `later`, per project in `.plan/plan.yaml`. `pm
plan` prints the week as a matrix (a row per item, a column per day, then
`week` and `later`) for one project or all of them, with the open items
from earlier weeks in their own block until each is moved or dropped;
nothing rolls over by itself. Named windows (a sprint, "Week 4") are a
`plan: windows:` list in project.yaml, edited with `pm plan window`. Over
MCP: `pm_plan_list`, `pm_plan_add`, `pm_plan_update`, and a `plan` block in
`pm_context`. The board's `T` opens the same matrix with a cursor, and the
cockpit has it as the Plan screen (`/plan`, key `5`). The old
plan of the day is replaced: today's focus (the board's star, the attention
queue's `focus` section, `/api/focus`) is derived from the plan items
standing on today, and `focus.yaml` is no longer read.

## 0.71.0 - 2026-10-13

Seven fixes out of an independent code review, each with the test that
was red before it. The worktree lock takeover now reads the lock it moved
aside and puts back a live rival's lock instead of deleting it, and refuses
an unreadable lock before moving anything. A task write that could not take
the project lock says so on stderr in storage's wording and still writes.
The cockpit's PR review runner escalates a cancel from SIGTERM to SIGKILL
when the process group ignores it, persists the deadline so a review
orphaned by a `pm serve` restart is still killed at its timeout, treats a
recycled pid as not running, and names the timeout it actually ran with.
`pm add` creates its task through the service layer, so its default status
is the project's first status like `pm_add_task`, and `pm context` takes
its rollup from the service (standalone doing tasks now newest first). The
MCP invariant tests run end to end through the server instead of
re-simulating the handlers. Five comments that contradicted the code say
what it does, `DeleteTaskResult` carries json tags, and storage has one
atomic write helper and one scratch-name function (scratch files are now
named `<file>.write.<pid>.<n>`).

## 0.70.0 - 2026-10-10

Nothing changes for a user; the code is easier to find your way around.
The executor (`pm work`, `pm run-epic`, `pm finish`, `pm executor` and
the `pm worker-guard` hook) moved out of `internal/cmd` into its own
package, `internal/executor`, and the helpers both sides use went into
small packages of their own (`internal/proc`, `internal/exitcode`,
`internal/projectarg`, `internal/ccpath`). `internal/cmd` is now the CLI
and registers the executor's commands. New tests pin the executor
commands' exit codes and command tree through the root command, and
`docs/architecture.md` draws the package layers from the import graph.
Five of the longest functions were split, each after tests pinned what it
did: the board's and the task detail's key handling, the Claude Code
launcher, the `run-epic` manager loop and a single `pm work` run. A feed
test that compared a fixed September date with today's clock no longer
expires.

## 0.69.0 - 2026-09-22

The session-start call fits again: the cross-project `pm_context` had
grown to 97k chars on a 13-project store and Claude Code refused it. A
tracker now lists only its open children (closed ones are counted, not
listed), the cross-project rollup carries open trackers as headers, the
doing-task body cap is 1500 runes, and a budget test on a store-shaped
fixture fails when either shape passes 60k chars. The CLI gained exit
codes for scripts - 2 bad usage, 3 not found, 4 conflict, 1 the rest -
prints its error once, keeps `--json` output alone on stdout, and
`pm add --id` refuses an id the project already holds.

## 0.68.0 - 2026-09-22

pm is documented for Codex as well as Claude Code. `pm docs guide` is the
new name of the agent-guide printer (`pm docs claude` stays as an alias),
its help shows both installs - `>> ~/.claude/CLAUDE.md` and
`>> ~/.codex/AGENTS.md` - and the guide's text is client-neutral, which
the test now asserts. README and docs/mcp.md carry the Codex
registration (`codex mcp add pm -- pm mcp`, the per-tool `approval_mode`
knob) next to the Claude Code one.

## 0.67.0 - 2026-09-22

The skills pm launches are not in this repository, and every surface now
says so before it matters: the README's Install has the clone-and-link step
for [mbalazy/claude-skills](https://github.com/mbalazy/claude-skills), `pm executor doctor` warns when `solo` or
`batch-finish-auto` is missing under the project's Claude config dir, and the
cockpit's solo launch preview carries the same warning.

## 0.66.0 - 2026-09-22

Review GitLab merge requests from the cockpit, not just GitHub pull requests.

## 0.65.0 - 2026-09-21

Eight fixes from the 2026-09-08 batch land. In the executor: a worktree
slot forks from `origin/<base>` instead of trying to hold a branch the
main checkout owns, `pm executor stats` reserves a row for aborted subs,
`run-epic` judges rerun skips by the sub's status rather than the result
word, `ResolveProject` case-folds candidate directory names, and a
project whose tasks cannot be read is reported on stderr instead of
dropped in silence. In the board: Enter toggles a status in the
column-visibility menu, a failed Codex worktree setup aborts with a toast,
and a worktree launch saves its session only once setup succeeded. Plus:
a released acceptance claim no longer comes back from its own heartbeat.

## 0.64.0 - 2026-09-20

Prepared for a public repository: the module path is now
`github.com/mbalazy/pm-cli`, a binary built without ldflags reports its
version from Go's build info instead of the word `dev`, the README was
rewritten for a stranger, and the long-form documentation moved under
[docs/](docs/README.md).

## 0.63.0 - 2026-09-16

The embedded agent guide slimmed to rules only, 22.0 KB down to 12.7 KB: a
guide that is pasted into every session pays for its own length.

## 0.62.0 - 2026-09-16

Timeline state lines carry their provenance - `[verified YYYY-MM-DD by
<command>]` or `[assumed]` - and a verified line older than a week is
reported as due for a re-check.

## 0.61.0 - 2026-09-16

Start an unattended solo session from the cockpit, as a `claude --bg`
background session.

## 0.60.0 - 2026-09-15

`pm timeline`: what happened *to* a project - events, decisions and dated
state snapshots - next to what happened *in* a task.

## 0.59.0 - 2026-09-06

Recorded what a false green taught: a server that answers is not an app that
mounted. The web runtime rig restarts Vite for every run and needs a browser
to see the shell render before it reports itself up.

## 0.58.1 - 2026-09-06

A pull request merged into the base branch closes its task: the agent moves
it to done itself, because a merge is evidence rather than a judgement call.

## 0.58.0 - 2026-09-05

The cockpit: `pm serve` with a JSON API, a change feed, an SSE event stream
and a React front end.

## 0.57.0 - 2026-09-05

A runtime phase in the executor, with a per-project rig hook.

## 0.56.0 - 2026-09-05

`executor.model` and `executor.effort` in the project profile, an `--effort`
flag, and `--tools` on the worker's argv.

## 0.55.0 - 2026-09-02

Per-subtask token accounting from the result envelope's `usage`: tokens, not
dollars, are what a subscription window meters. Workers can run under a slim
`executor.worker_claude_config_dir`.

## 0.54.3 and earlier

69 more releases, back to 0.7.4 on 2026-03-05 - the oldest version the
Makefile's `VERSION` line records. See `git log -L 1,1:Makefile`.
