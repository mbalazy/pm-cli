import { Link } from '@tanstack/react-router'
import { useState } from 'react'

import { usePlanMutation } from '../api/mutations'
import { usePlan, useProjects } from '../api/queries'
import type { PlanRow, PlanUpdateBody } from '../api/types'
import { PlanMatrix } from '../components/PlanMatrix'
import { SectionHead } from '../components/SectionHead'
import {
  PLAN_LEGEND,
  addDays,
  countsLine,
  planColumns,
  planGroups,
  weekTitle,
} from '../lib/planView'

// The Plan screen: one week of the plan as the matrix `pm plan` prints -
// `?p=` narrows it to a project, `?w=` picks the week. The open items from
// earlier weeks stand on top until each is moved or dropped; nothing moves by
// itself. Composition only: the placement is the server's, the columns and
// groups are lib/planView's.

export function PlanPage({ project, week }: { project: string; week: string }) {
  const plan = usePlan(project, week)
  const projects = useProjects()
  const mutate = usePlanMutation()
  const [text, setText] = useState('')
  const [addTo, setAddTo] = useState('')

  const view = plan.data
  const slugs = (projects.data?.projects ?? []).filter((p) => !p.archived).map((p) => p.slug)
  const target = project !== '' ? project : addTo !== '' ? addTo : (slugs[0] ?? '')
  const search = (w: string) => ({ ...(project !== '' ? { p: project } : {}), ...(w ? { w } : {}) })
  const onUpdate = (row: PlanRow, body: PlanUpdateBody) =>
    mutate.mutate({ kind: 'update', project: row.project, id: row.id, body })

  if (plan.isError) return <p className="p-4 text-sm text-crit">{plan.error.message}</p>
  if (!view) return <p className="p-4 text-sm text-ink-3">loading the plan…</p>

  const columns = planColumns(view)
  const groups = planGroups(view)
  return (
    <div className="mx-auto max-w-5xl space-y-5 p-4">
      <SectionHead title="Plan" count={weekTitle(view)} why={countsLine(view.counts)}>
        <Link to="/plan" search={search(addDays(view.week_start, -7))} aria-label="previous week">
          ←
        </Link>
        <Link to="/plan" search={search('')}>
          this week
        </Link>
        <Link to="/plan" search={search(addDays(view.week_start, 7))} aria-label="next week">
          →
        </Link>
      </SectionHead>

      <nav aria-label="Plan scope" className="flex flex-wrap gap-1 text-sm">
        <Link
          to="/plan"
          search={week ? { w: week } : {}}
          className={`rounded-sm px-2 py-0.5 ${project === '' ? 'bg-paper-2 font-medium text-ink' : 'text-ink-2'}`}
        >
          all projects
        </Link>
        {slugs.map((s) => (
          <Link
            key={s}
            to="/plan"
            search={{ p: s, ...(week ? { w: week } : {}) }}
            className={`rounded-sm px-2 py-0.5 ${project === s ? 'bg-paper-2 font-medium text-ink' : 'text-ink-2'}`}
          >
            {s}
          </Link>
        ))}
      </nav>

      {view.overdue.length > 0 && (
        <section aria-label="From earlier weeks">
          <SectionHead
            level={3}
            title="From earlier weeks"
            count={view.overdue.length}
            why="move or drop each - nothing moves by itself"
          />
          <ul className="text-sm">
            {view.overdue.map((row) => (
              <li
                key={`${row.project}:${row.id}`}
                className="flex flex-wrap items-baseline gap-x-3 border-b border-rule py-1"
              >
                <span className="text-xs text-ink-3">{row.project}</span>
                <span className="num text-xs text-ink-3">{row.id}</span>
                <span>{row.title}</span>
                <span className="text-xs text-ink-3">
                  was {row.label}
                  {(row.moves ?? 0) > 0 ? ` · moved ${row.moves}×` : ''}
                </span>
                <span className="ml-auto flex gap-1 text-xs">
                  {(
                    [
                      ['today', { when: 'today' }],
                      ['this week', { when: 'week' }],
                      ['next week', { when: 'next' }],
                      ['later', { when: 'later' }],
                      ['done', { status: 'done' }],
                      ['drop', { status: 'dropped' }],
                    ] as const
                  ).map(([label, body]) => (
                    <button
                      key={label}
                      type="button"
                      disabled={mutate.isPending}
                      aria-label={`${label}: ${row.title}`}
                      className="px-1.5 text-ink-2 hover:text-ink"
                      onClick={() => onUpdate(row, body)}
                    >
                      {label}
                    </button>
                  ))}
                </span>
              </li>
            ))}
          </ul>
        </section>
      )}

      {groups.length === 0 ? (
        <p className="text-sm text-ink-3">Nothing planned for this week.</p>
      ) : (
        <div className="overflow-x-auto">
          <PlanMatrix
            groups={groups}
            columns={columns}
            week={view.week}
            showProjects={project === ''}
            busy={mutate.isPending}
            onUpdate={onUpdate}
          />
          <p className="mt-2 text-xs text-ink-3">{PLAN_LEGEND}</p>
        </div>
      )}

      <form
        className="flex flex-wrap items-center gap-2 text-sm"
        onSubmit={(e) => {
          e.preventDefault()
          if (text.trim() === '' || target === '') return
          mutate.mutate(
            { kind: 'add', project: target, text: text.trim(), when: view.week },
            { onSuccess: () => setText('') },
          )
        }}
      >
        {project === '' && (
          <select
            aria-label="project"
            value={target}
            onChange={(e) => setAddTo(e.target.value)}
            className="rounded-sm border border-rule bg-paper px-1 py-1"
          >
            {slugs.map((s) => (
              <option key={s}>{s}</option>
            ))}
          </select>
        )}
        <input
          aria-label="new plan item"
          value={text}
          onChange={(e) => setText(e.target.value)}
          placeholder="add to this week: a ticket, a meeting, anything"
          className="min-w-0 flex-1 rounded-sm border border-rule bg-paper px-2 py-1"
        />
        <button
          type="submit"
          disabled={mutate.isPending || text.trim() === ''}
          className="rounded-sm border border-rule px-2 py-1"
        >
          add
        </button>
      </form>
      {mutate.isError && <p className="text-sm text-crit">{mutate.error.message}</p>}
    </div>
  )
}
