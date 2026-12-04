import { Link } from '@tanstack/react-router'

import type { PlanRow, PlanUpdateBody } from '../api/types'
import type { PlanColumn, PlanGroup } from '../lib/planView'
import { moveTo, onDay, planMark } from '../lib/planView'

// The week as a matrix: a row per plan item, a column per day, then "week"
// (this week, no day) and "later". A click on an empty cell moves the item
// there; the buttons on the right close, drop or reopen it. Props in, JSX
// out - the columns and the groups are lib/planView's.

interface Props {
  groups: PlanGroup[]
  columns: PlanColumn[]
  /** The viewed week as the API names it ("2026-W49") - the target of the week column. */
  week: string
  /** Show the project heads (the all-projects view). */
  showProjects: boolean
  busy: boolean
  onUpdate: (row: PlanRow, body: PlanUpdateBody) => void
}

const cell = 'w-12 px-0 py-1 text-center align-middle'

export function PlanMatrix({ groups, columns, week, showProjects, busy, onUpdate }: Props) {
  return (
    <table aria-label="Plan of the week" className="w-full border-collapse text-sm">
      <thead>
        <tr className="border-b border-rule-strong text-xs text-ink-3">
          <th className="py-1 text-left font-normal">item</th>
          {columns.map((c) => (
            <th
              key={c.day}
              className={`${cell} font-normal ${c.today ? 'bg-highlight text-highlight-ink' : ''}`}
            >
              <div className={c.today ? 'font-medium' : ''}>{c.name}</div>
              <div className="num">{c.date}</div>
            </th>
          ))}
          <th className={`${cell} font-normal`}>week</th>
          <th className="px-2 py-1 text-left font-normal">later</th>
          <th className="py-1" />
        </tr>
      </thead>
      {groups.map((g) => (
        <tbody key={g.project}>
          {showProjects && (
            <tr>
              <th
                colSpan={columns.length + 4}
                className="pt-3 pb-0.5 text-left text-xs font-medium text-ink-2"
              >
                <Link to="/plan" search={{ p: g.project }} className="hover:underline">
                  {g.project}
                </Link>
                {g.window && <span className="font-normal text-ink-3"> · {g.window}</span>}
              </th>
            </tr>
          )}
          {g.rows.map((row) => (
            <PlanRowLine
              key={`${row.project}:${row.id}`}
              row={row}
              columns={columns}
              week={week}
              busy={busy}
              onUpdate={onUpdate}
            />
          ))}
        </tbody>
      ))}
    </table>
  )
}

interface RowProps {
  row: PlanRow
  columns: PlanColumn[]
  week: string
  busy: boolean
  onUpdate: (row: PlanRow, body: PlanUpdateBody) => void
}

function PlanRowLine({ row, columns, week, busy, onUpdate }: RowProps) {
  const open = row.status === 'open'
  const closed = !open
  const mark = planMark(row)
  // A fixed date stays on its day; a closed item is reopened before it moves.
  const movable = open && row.kind !== 'date' && !busy
  const target = (label: string, when: string, here: boolean, today = false, joined = false) => (
    <td className={`${cell} ${today ? 'bg-highlight/40' : ''}`}>
      {here ? (
        <span
          aria-label={`${row.title}: ${label}`}
          className={`relative block ${closed ? 'text-ink-3' : 'text-ink'}`}
        >
          {/* An item taking several days: a line joins this day to the next. */}
          {joined && (
            <span aria-hidden className="absolute top-1/2 left-1/2 h-px w-full bg-current" />
          )}
          <span className="relative">{mark}</span>
        </span>
      ) : movable ? (
        <button
          type="button"
          aria-label={`move ${row.title} to ${label}`}
          title={`move to ${label}`}
          className="h-5 w-full text-ink-3/40 hover:bg-paper-2 hover:text-ink"
          onClick={() => onUpdate(row, { when })}
        >
          ·
        </button>
      ) : (
        <span className="text-ink-3/40">·</span>
      )}
    </td>
  )
  return (
    <tr className="border-b border-rule hover:bg-paper-2/50">
      <td className={`py-1 pr-2 ${closed ? 'text-ink-3 line-through' : ''}`}>
        <span className="num mr-2 text-xs text-ink-3 no-underline">{row.id}</span>
        {row.task ? (
          <Link
            to="/p/$slug/t/$id"
            params={{ slug: row.project, id: row.task }}
            className="hover:underline"
          >
            {row.title}
          </Link>
        ) : (
          row.title
        )}
        {(row.moves ?? 0) > 0 && (
          <span className="ml-2 text-xs text-ink-3" title="times moved to a later window">
            moved {row.moves}×
          </span>
        )}
      </td>
      {columns.map((c, i) => (
        <PlanCell key={c.day}>
          {target(
            `${c.name} ${c.date}`,
            moveTo(row, c.day),
            onDay(row, c.day),
            c.today,
            i < columns.length - 1 && onDay(row, c.day) && onDay(row, columns[i + 1].day),
          )}
        </PlanCell>
      ))}
      <PlanCell>{target('this week', week, row.slot === 'week')}</PlanCell>
      <td className="px-2 py-1 text-xs whitespace-nowrap text-ink-2">
        {row.slot === 'later' ? (
          <span>
            {mark} {row.label ?? ''}
          </span>
        ) : movable ? (
          <button
            type="button"
            aria-label={`move ${row.title} to later`}
            className="text-ink-3/60 hover:text-ink"
            onClick={() => onUpdate(row, { when: 'later' })}
          >
            later
          </button>
        ) : null}
      </td>
      <td className="py-1 text-right text-xs whitespace-nowrap">
        {open ? (
          <>
            {row.kind !== 'date' && (
              <button
                type="button"
                disabled={busy}
                aria-label={`done: ${row.title}`}
                className="px-1.5 text-ink-2 hover:text-ink"
                onClick={() => onUpdate(row, { status: 'done' })}
              >
                done
              </button>
            )}
            <button
              type="button"
              disabled={busy}
              aria-label={`drop: ${row.title}`}
              className="px-1.5 text-ink-3 hover:text-ink"
              onClick={() => onUpdate(row, { status: 'dropped' })}
            >
              drop
            </button>
          </>
        ) : (
          <button
            type="button"
            disabled={busy}
            aria-label={`reopen: ${row.title}`}
            className="px-1.5 text-ink-3 hover:text-ink"
            onClick={() => onUpdate(row, { status: 'open' })}
          >
            reopen
          </button>
        )}
      </td>
    </tr>
  )
}

/** `target` already returns the <td>; this only gives the map a keyed parent. */
function PlanCell({ children }: { children: React.ReactNode }) {
  return <>{children}</>
}
