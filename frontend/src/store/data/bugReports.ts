import { platformCapabilities } from '@/platform/context'
import { sessionEpoch } from '@/sessionSync'
import { isLoggedOut } from '@/loggedOut'
import { bugReportJournal } from '@/bugReports/journal'
import { getNativeBugReportContext, prepareNativeBugReport, submitNativeBugReport } from '@/bugReports/native'
import { prepareBrowserBugReport } from '@/bugReports/browser'
import type { BugReportDiagnostics, BugReportRequest } from '@/bugReports/types'
import { postBugReport, readBugReport, readBugReports } from './adapters/bugReportRequests'

export const MAX_REPORT_DESCRIPTION = 2_000
export const MAX_REPORT_STEPS = 4_000

export type BugReportInput = Omit<BugReportRequest, 'diagnostics'>
export type BugReportSnapshot = { diagnostics: BugReportDiagnostics; snapshotId?: string }

export function bugReportContext(userId: number | undefined): string | null {
  if (!userId) return null
  return platformCapabilities.kind === 'desktop' ? getNativeBugReportContext()
    : isLoggedOut() ? null : `${userId}:${sessionEpoch()}`
}

export function prepareBugReport(context: string): Promise<BugReportSnapshot> {
  const events = bugReportJournal.snapshot(context)
  return platformCapabilities.kind === 'desktop'
    ? prepareNativeBugReport(context, events)
    : Promise.resolve({ diagnostics: prepareBrowserBugReport(events) })
}

export function sendBugReport(context: string, snapshot: BugReportSnapshot, input: BugReportInput, signal: AbortSignal) {
  if (platformCapabilities.kind === 'desktop') {
    if (!snapshot.snapshotId) throw new Error('BUG_REPORT_SNAPSHOT_MISSING')
    return submitNativeBugReport(context, snapshot.snapshotId, input)
  }
  const request = { ...input, diagnostics: snapshot.diagnostics }
  if (new TextEncoder().encode(JSON.stringify(request)).length > 64 * 1024) {
    throw Object.assign(new Error('BUG_REPORT_BODY_TOO_LARGE'), { status: 413 })
  }
  return postBugReport(request, signal, context.slice(context.indexOf(':') + 1))
}

function requireWebSupport() {
  if (platformCapabilities.kind !== 'web' || isLoggedOut()) throw new Error('BUG_REPORT_SUPPORT_UNAVAILABLE')
  return sessionEpoch()
}

export const bugReportSupport = {
  list(limit: number, offset: number, signal: AbortSignal) {
    return readBugReports(limit, offset, signal, requireWebSupport())
  },
  detail(id: number, signal: AbortSignal) {
    return readBugReport(id, signal, requireWebSupport())
  },
}

export function bugReportError(error: unknown) {
  if (!error || typeof error !== 'object') return { status: undefined, code: undefined }
  const value = error as { status?: number; code?: string; response?: { status?: number } }
  return { status: value.response?.status ?? value.status, code: value.code }
}
