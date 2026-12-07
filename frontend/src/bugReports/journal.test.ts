import { describe, expect, it } from 'vitest'
import { createBugReportJournal, recentReportEvents, REPORT_EVENT_LIMIT, REPORT_EVENT_WINDOW_MS } from './journal'

describe('bug report event journal', () => {
  it('only captures allowlisted route names and a typed planner action in a session', () => {
    const journal = createBugReportJournal(() => 100)
    journal.record(null, 'navigation', 'planner')
    journal.record('one', 'navigation', '/planner?personal_id=1')
    journal.record('one', 'action', 'resources')
    journal.record('one', 'navigation', 'planner')
    journal.record('one', 'action', 'planner')
    expect(journal.snapshot('one')).toEqual([
      { at: 100, kind: 'action', code: 'resource_usage_opened', route: 'planner' },
      { at: 100, kind: 'navigation', code: 'opened', route: 'planner' },
    ])
    expect(journal.snapshot('two')).toEqual([])
    expect(journal.snapshot('one')).toEqual([])
  })

  it('shares the limit between actions and errors and ignores expired or future times', () => {
    let now = 2 * REPORT_EVENT_WINDOW_MS
    const journal = createBugReportJournal(() => now)
    for (let i = 0; i < REPORT_EVENT_LIMIT + 10; i++) {
      now++
      journal.record('one', 'action', 'planner')
    }
    const rows = recentReportEvents([
      ...journal.snapshot('one'),
      { at: now, kind: 'error', code: 'server_error', status: 500 },
      { at: now - REPORT_EVENT_WINDOW_MS - 1, kind: 'error', code: 'expired' },
      { at: now + 1, kind: 'error', code: 'future' },
    ], now)
    expect(rows).toHaveLength(REPORT_EVENT_LIMIT)
    expect(rows.filter(row => row.kind === 'error')).toEqual([{ at: now, kind: 'error', code: 'server_error', status: 500 }])
    now += REPORT_EVENT_WINDOW_MS + 1
    expect(journal.snapshot('one')).toEqual([])
  })
})
