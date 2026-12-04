# The plan

What you INTEND to do, placed in windows of time. The plan is the forward-looking twin of the [timeline](journals-and-timeline.md): the timeline records what happened to a project and is append-only; the plan says what is coming and is edited in place.

It exists because the plan of a week had nowhere to live. Written into a task, it grew that task by a hundred kilobytes in five days, mixed three things (the plan, the state of the project, a diary of events), and died with the week, because the next week needed a new task.

## The model

- **An item is one line, and it is not a task.** Most of what a week holds is a ticket, a merge request, a meeting, a call. An item may link a pm task of its project (`task`), and then it reads as done once that task is `done` or `archived` - derived on read, nothing is written back. References (`refs`) are free text: a ticket key, a URL.
- **An item stands in a window** (`when`):

  | value | means |
  |---|---|
  | `2026-12-07` | a day |
  | `2026-W50` | an ISO week |
  | `2026-12` | a month - the rough "some time beyond this week" |
  | `@Sprint 27` | a named window the project defines |
  | `later` | no window yet |

  On input the CLI and the MCP tools also take `today`, `tomorrow`, a weekday of the current week (`mon`..`sun`, `pn`..`nd`), `week` (the default), `next`, `month`, `next-month`.
- **Two kinds.** `todo` is something to do. `date` is a fixed point in time - the end of a sprint, a demo, a day off: it stands on its day, is never done and never becomes overdue.
- **Three statuses.** `open`, `done`, `dropped` (decided not to do). An item added by mistake is removed; an item that was planned and not done is dropped, so the week keeps its record.
- **Nothing moves by itself.** An open item whose window ended before the current week is *overdue* and stands in its own block, "From earlier weeks", until it is moved or dropped. Moving an item to a later window is counted on it (`moves`); at three the matrix flags it - by then it is a wish, not a plan.

## Windows per project

A project plans in calendar weeks unless its `project.yaml` names windows:

```yaml
plan:
  windows:
    - name: Sprint 27
      from: "2026-11-30"
      to: "2026-12-11"
    - name: Sprint 28
      from: "2026-12-14"
      to: "2026-12-25"
```

Edit the block by hand or with `pm plan window set "<name>" <from> <to>` (the same command re-dates a window) and `pm plan window rm "<name>"`. An item in `@Sprint 27` stands in the `week` column while the sprint runs, under `later` before it starts, and in "From earlier weeks" once it has ended. An item naming a window the project does not define reads as `later`.

## The view of a week

`storage.BuildPlanView` places every item of the asked projects (one, or every active one) in one week:

| slot | what stands there |
|---|---|
| `overdue` | open, window ended before the CURRENT week |
| `day` | on a day of the viewed week; a closed item planned earlier shows on the day it was closed |
| `week` | in the viewed week, or in a project window running in it, no day |
| `later` | beyond the viewed week (next week, a month, a future window) or no window at all |

`pm plan` draws it as a matrix - a row per item, a column per day:

```
Plan · all projects · week 7-13.12 (2026-W50)   today: Wed 9.12

From earlier weeks (1) - move or drop each:
  acme          p9   left over                                 was 30.11-6.12 · moved 2x

                                             Mon   Tue  [Wed]  Thu   Fri   week  later
                                             7.12  8.12  9.12 10.12 11.12

acme · Sprint 27 (30.11-11.12)
  p2   done on monday                         ✓     ·     ·     ·     ·     ·
  p1   review the merge request               ·     ·     ●     ·     ·     ·
  p4   sprint ends                            ·     ·     ·     ·     ◆     ·
  p3   write the report                       ·     ·     ·     ·     ·     ●

orbit
  p1   invoice                                ·     ·     ·     ·     ·     ·    ● January 2027
```

Marks: `●` open, `✓` done, `✗` dropped, `◆` a date - a fixed point in time such as a meeting or the end of a sprint (`pm plan add --date`), which is never done and never overdue. An item taking several days in a row (`when` = `<day>..<day>`, e.g. `mon..wed` or `2026-12-07..2026-12-09`) carries its mark on each of them, joined by a line (`●─────●─────●`); in a week it only partly falls into, it shows the days inside that week. The legend is printed under every matrix. Weekend columns appear only when something stands on them. The same renderer (`internal/planview`) draws the board's plan view.

## Surfaces

- **CLI**: `pm plan [project] [--all] [--week next] [--today] [--json]`, `pm plan add|move|done|drop|reopen|edit|rm`, `pm plan window [set|rm]` - see [cli.md](cli.md).
- **MCP**: `pm_plan_list`, `pm_plan_add`, `pm_plan_update` - see [mcp.md](mcp.md). `pm_context` carries a `plan` block: today's open items and the counts.
- **Board**: `T` opens the plan view - the same matrix with a cursor (the whole selected row is highlighted); `h`/`l` walk an item from column to column (a several-day item moves whole, a day at a time), `>` / `<` make it a day longer / shorter, `o` opens the task an item stands for, `t` on a card of the board toggles the task on today ([board.md](board.md)).
- **Cockpit**: the Plan screen (`/plan`, key `5`) - the same matrix in the browser; a click on a cell moves the item ([cockpit.md](cockpit.md)).
- **Today's focus** (the attention queue's `focus` section, `pm_context`'s `focus_tasks`, the cockpit's `/api/focus`, the board's ★) is derived from the plan: the tasks linked from the open items standing on today. The old plan of the day (`focus.yaml`) is no longer read.

## Storage

One YAML file per project, `<projectDir>/.plan/plan.yaml` (`next_id` + `items`), written atomically under the project lock. An item's id is `p<n>`, unique within its project; across projects it is addressed as `<project>:p<n>`.
