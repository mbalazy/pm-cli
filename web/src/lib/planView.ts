import type { PlanResult, PlanRow } from '../api/types'

// The week's plan as a matrix: which day columns to draw, where a row's mark
// goes, how the rows group. Pure - the server already placed every row in a
// slot (overdue / day / week / later); nothing here re-derives a window.

export interface PlanColumn {
  /** YYYY-MM-DD */
  day: string
  /** "Mon" */
  name: string
  /** "30.11" */
  date: string
  today: boolean
}

const DAY_NAMES = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun']

/** `iso` (YYYY-MM-DD) moved by `n` days; UTC arithmetic, so no zone can shift the day. */
export function addDays(iso: string, n: number): string {
  const [y, m, d] = iso.split('-').map(Number)
  return new Date(Date.UTC(y, m - 1, d + n)).toISOString().slice(0, 10)
}

/** "2026-11-30" -> "30.11" */
export function shortDate(iso: string): string {
  const [, m, d] = iso.split('-').map(Number)
  return `${d}.${m}`
}

/** Monday to Friday, plus a weekend day only when something stands on it or it is today. */
export function planColumns(view: Pick<PlanResult, 'week_start' | 'today' | 'rows'>): PlanColumn[] {
  const used = new Set(view.rows.filter((r) => r.slot === 'day').flatMap((r) => [r.day, r.day_to]))
  const out: PlanColumn[] = []
  for (let i = 0; i < 7; i++) {
    const day = addDays(view.week_start, i)
    if (i >= 5 && !used.has(day) && day !== view.today) continue
    out.push({ day, name: DAY_NAMES[i], date: shortDate(day), today: day === view.today })
  }
  return out
}

/** "30.11-6.12 · 2026-W49" */
export function weekTitle(view: Pick<PlanResult, 'week_start' | 'week_end' | 'week'>): string {
  return `${shortDate(view.week_start)}-${shortDate(view.week_end)} · ${view.week}`
}

/** Does the row stand on `day`: its one day, or any of the several it takes. */
export function onDay(row: Pick<PlanRow, 'slot' | 'day' | 'day_to'>, day: string): boolean {
  if (row.slot !== 'day' || row.day === undefined) return false
  return row.day_to === undefined ? row.day === day : row.day <= day && day <= row.day_to
}

/**
 * The `when` a click on `day` sends: the day itself, or - for an item taking
 * several days - the same number of days starting there, so a move never
 * shortens it.
 */
export function moveTo(row: Pick<PlanRow, 'when'>, day: string): string {
  const m = /^(\d{4}-\d{2}-\d{2})\.\.(\d{4}-\d{2}-\d{2})$/.exec(row.when)
  if (!m) return day
  const days = Math.round((Date.parse(m[2]) - Date.parse(m[1])) / 86_400_000)
  return `${day}..${addDays(day, days)}`
}

export const PLAN_LEGEND =
  '● to do · ●─● several days · ◆ fixed date, not a to-do · ✓ done · ✕ dropped'

/** The mark in a row's cell: a closed item reads closed wherever it stands. */
export function planMark(row: Pick<PlanRow, 'status' | 'kind'>): string {
  if (row.status === 'done') return '✓'
  if (row.status === 'dropped') return '✕'
  return row.kind === 'date' ? '◆' : '●'
}

export interface PlanGroup {
  project: string
  /** The named window running in the viewed week ("Sprint 27"), if any. */
  window?: string
  rows: PlanRow[]
}

/** The week's rows then the later ones, grouped by project in first-seen order. */
export function planGroups(view: Pick<PlanResult, 'rows' | 'later' | 'windows'>): PlanGroup[] {
  const groups = new Map<string, PlanGroup>()
  for (const row of [...view.rows, ...view.later]) {
    let g = groups.get(row.project)
    if (!g) {
      g = { project: row.project, window: view.windows?.[row.project]?.name, rows: [] }
      groups.set(row.project, g)
    }
    g.rows.push(row)
  }
  return [...groups.values()]
}

/** "open this week 5 · today 2 · done 1 · later 3" */
export function countsLine(c: PlanResult['counts']): string {
  const parts = [
    `open this week ${c.week}`,
    `today ${c.today}`,
    `done ${c.done}`,
    `later ${c.later}`,
  ]
  if (c.overdue > 0) parts.push(`from earlier weeks ${c.overdue}`)
  return parts.join(' · ')
}
