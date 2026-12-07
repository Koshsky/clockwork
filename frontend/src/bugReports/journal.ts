import { BUG_REPORT_ROUTES, type BugReportEvent } from './types'

export const REPORT_EVENT_LIMIT = 50
export const REPORT_EVENT_WINDOW_MS = 15 * 60 * 1000
const routes = new Set<string>(BUG_REPORT_ROUTES)

export function recentReportEvents(events: BugReportEvent[], now: number): BugReportEvent[] {
  return events.filter(event => Number.isSafeInteger(event.at) && event.at > 0 && event.at >= now - REPORT_EVENT_WINDOW_MS && event.at <= now)
    .sort((a, b) => b.at - a.at)
    .slice(0, REPORT_EVENT_LIMIT)
}

export function createBugReportJournal(now = Date.now) {
  let context: string | null = null
  let events: BugReportEvent[] = []

  function reset(next: string | null) {
    if (context === next) return
    context = next
    events = []
  }

  function record(next: string | null, kind: 'navigation' | 'action', route: unknown) {
    reset(next)
    if (!context || typeof route !== 'string' || !routes.has(route)) return
    if (kind === 'action' && route !== 'planner') return
    const at = now()
    const code = kind === 'navigation' ? 'opened' : 'resource_usage_opened'
    events = recentReportEvents([{ at, kind, code, route }, ...events], at)
  }

  function snapshot(next: string | null) {
    reset(next)
    events = recentReportEvents(events, now())
    return events.map(event => ({ ...event }))
  }

  return { reset, record, snapshot }
}

export const bugReportJournal = createBugReportJournal()

export const guestBugReportJournal = createBugReportJournal()
