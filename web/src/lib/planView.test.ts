import { describe, expect, it } from 'vitest'

import type { PlanRow } from '../api/types'
import {
  addDays,
  countsLine,
  moveTo,
  onDay,
  planColumns,
  planGroups,
  planMark,
  shortDate,
  weekTitle,
} from './planView'

const row = (over: Partial<PlanRow>): PlanRow => ({
  project: 'acme',
  id: 'p1',
  when: '2026-W49',
  status: 'open',
  title: 'x',
  slot: 'week',
  ...over,
})

describe('planView', () => {
  it('moves days across a month and a year end', () => {
    expect(addDays('2026-11-30', 1)).toBe('2026-12-01')
    expect(addDays('2026-12-28', 7)).toBe('2027-01-04')
    expect(addDays('2026-12-07', -7)).toBe('2026-11-30')
    expect(shortDate('2026-12-04')).toBe('4.12')
  })

  it('draws Monday to Friday and a weekend day only when it is used', () => {
    const base = { week_start: '2026-11-30', today: '2026-12-04', rows: [] as PlanRow[] }
    const cols = planColumns(base)
    expect(cols.map((c) => c.name)).toEqual(['Mon', 'Tue', 'Wed', 'Thu', 'Fri'])
    expect(cols.filter((c) => c.today).map((c) => c.date)).toEqual(['4.12'])
    const sat = planColumns({ ...base, rows: [row({ slot: 'day', day: '2026-12-05' })] })
    expect(sat.map((c) => c.name)).toEqual(['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'])
    const sunday = planColumns({ ...base, today: '2026-12-06' })
    expect(sunday.at(-1)?.name).toBe('Sun')
  })

  it('marks a closed item closed and a fixed date as a diamond', () => {
    expect(planMark(row({}))).toBe('●')
    expect(planMark(row({ kind: 'date' }))).toBe('◆')
    expect(planMark(row({ status: 'done' }))).toBe('✓')
    expect(planMark(row({ status: 'dropped', kind: 'date' }))).toBe('✕')
  })

  it('groups the week and later rows by project, with the running window', () => {
    const groups = planGroups({
      rows: [row({ id: 'p1' }), row({ id: 'p2', project: 'orbit' })],
      later: [row({ id: 'p3', slot: 'later' })],
      windows: { acme: { name: 'Sprint 27', from: '2026-11-30', to: '2026-12-11' } },
    })
    expect(groups.map((g) => [g.project, g.window, g.rows.map((r) => r.id)])).toEqual([
      ['acme', 'Sprint 27', ['p1', 'p3']],
      ['orbit', undefined, ['p2']],
    ])
  })

  it('words the title and the counts', () => {
    expect(weekTitle({ week_start: '2026-11-30', week_end: '2026-12-06', week: '2026-W49' })).toBe(
      '30.11-6.12 · 2026-W49',
    )
    expect(countsLine({ today: 2, week: 5, overdue: 0, later: 3, done: 1 })).toBe(
      'open this week 5 · today 2 · done 1 · later 3',
    )
    expect(countsLine({ today: 0, week: 0, overdue: 2, later: 0, done: 0 })).toContain(
      'from earlier weeks 2',
    )
  })

  it('places an item taking several days on each of them and moves it whole', () => {
    const span = row({
      slot: 'day',
      day: '2026-12-01',
      day_to: '2026-12-03',
      when: '2026-12-01..2026-12-03',
    })
    expect(
      ['2026-11-30', '2026-12-01', '2026-12-02', '2026-12-03', '2026-12-04'].map((d) =>
        onDay(span, d),
      ),
    ).toEqual([false, true, true, true, false])
    expect(onDay(row({ slot: 'day', day: '2026-12-01' }), '2026-12-01')).toBe(true)
    expect(onDay(row({ slot: 'week' }), '2026-12-01')).toBe(false)
    expect(moveTo(span, '2026-12-03')).toBe('2026-12-03..2026-12-05')
    expect(moveTo(row({ when: '2026-12-01' }), '2026-12-04')).toBe('2026-12-04')
    const sat = planColumns({
      week_start: '2026-11-30',
      today: '2026-12-01',
      rows: [row({ slot: 'day', day: '2026-12-04', day_to: '2026-12-05' })],
    })
    expect(sat.at(-1)?.name).toBe('Sat')
  })
})
