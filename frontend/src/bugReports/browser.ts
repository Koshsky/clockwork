import { guestWebDiagnostics, webDiagnostics } from '@/diagnostics/web'
import { readBugReportBackendVersion } from '@/store/data/adapters/bugReportRequests'
import { recentReportEvents, REPORT_EVENT_WINDOW_MS } from './journal'
import type { BugReportDiagnostics, BugReportEvent, BugReportMode } from './types'

export function browserEnvironment(ua: string) {
  const matchers = [
    ['Edge', /Edg(?:A|iOS)?\/(\d{1,6})\./],
    ['Opera', /OPR\/(\d{1,6})\./],
    ['Firefox', /(?:Firefox|FxiOS)\/(\d{1,6})\./],
    ['Chromium', /(?:Chrome|CriOS|Chromium)\/(\d{1,6})\./],
    ['Safari', /Version\/(\d{1,6})\.[^ ]* .*Safari\//],
  ] as const
  const os = /iPhone|iPad|iPod/.test(ua) ? 'iOS'
    : /Android/.test(ua) ? 'Android'
      : /Windows/.test(ua) ? 'Windows'
        : /Macintosh|Mac OS X/.test(ua) ? 'macOS'
          : /Linux/.test(ua) ? 'Linux' : undefined
  for (const [browser, pattern] of matchers) {
    const version = pattern.exec(ua)?.[1]
    if (version) return { os, browser, runtime_version: version }
  }
  return { os }
}

function dimension(value: number) {
  return Number.isInteger(value) && value > 0 && value <= 65535 ? value : undefined
}

export async function prepareBrowserBugReport(
  trail: BugReportEvent[], mode: BugReportMode, signal: AbortSignal,
): Promise<BugReportDiagnostics> {
  signal.throwIfAborted()
  const diagnostics = mode === 'anonymous' ? guestWebDiagnostics : webDiagnostics
  const scope = diagnostics.contextToken()
  if (!diagnostics.backendVersion.value) {
    const version = await readBugReportBackendVersion(signal).catch(() => undefined)
    signal.throwIfAborted()
    if (diagnostics.contextToken() !== scope) {
      throw Object.assign(new Error('BUG_REPORT_CONTEXT_CHANGED'), { code: 'BUG_REPORT_CONTEXT_CHANGED' })
    }
    if (version && !diagnostics.backendVersion.value) diagnostics.rememberBackendVersion(version, scope)
  }
  const history = diagnostics.snapshot()
  const now = Date.now()
  const errors = history.records.map<BugReportEvent>(event => ({
    at: event.last_seen,
    kind: 'error',
    code: event.failure,
    status: event.diagnostic.status,
    request_id: event.diagnostic.request_id,
    // Aggregated diagnostic records may contain hits from before the report window.
    count: event.first_seen >= now - REPORT_EVENT_WINDOW_MS ? event.count : undefined,
  }))
  return {
    schema: 1,
    platform: 'web',
    frontend_version: history.frontend_version,
    backend_version: history.backend_version,
    ...browserEnvironment(navigator.userAgent),
    viewport_width: dimension(window.innerWidth),
    viewport_height: dimension(window.innerHeight),
    events: recentReportEvents([...trail, ...errors], now),
  }
}
