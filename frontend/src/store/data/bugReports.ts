import { platformCapabilities } from '@/platform/context'
import { sessionEpoch } from '@/sessionSync'
import { isLoggedOut } from '@/loggedOut'
import { bugReportJournal, guestBugReportJournal } from '@/bugReports/journal'
import { getNativeBugReportContext, prepareNativeBugReport, submitNativeBugReport } from '@/bugReports/native'
import { prepareBrowserBugReport } from '@/bugReports/browser'
import type { BugReportDiagnostics, BugReportMode, BugReportRequest } from '@/bugReports/types'
import { postAnonymousBugReport, postBugReport, readBugReport, readBugReports } from './adapters/bugReportRequests'

export const MAX_REPORT_DESCRIPTION = 2_000
export const MAX_REPORT_STEPS = 4_000

export type BugReportInput = Omit<BugReportRequest, 'diagnostics'>
export type BugReportSnapshot = { diagnostics: BugReportDiagnostics; snapshotId?: string }

export function bugReportMode(context: string): BugReportMode {
  return context.startsWith('anonymous:') ? 'anonymous' : 'authenticated'
}

export function bugReportContext(userId: number | undefined, allowGuest = false): string | null {
  if (!userId && !allowGuest) return null
  const mode = userId ? 'authenticated' : 'anonymous'
  if (platformCapabilities.kind === 'desktop') {
    const nativeContext = getNativeBugReportContext(mode)
    return nativeContext ? `${mode}:${nativeContext}` : null
  }
  if (userId) return isLoggedOut() ? null : `${mode}:${userId}:${sessionEpoch()}`
  return `${mode}:${sessionEpoch()}`
}

function nativeReportContext(context: string) {
  return context.slice(context.indexOf(':') + 1)
}

export function prepareBugReport(context: string, signal: AbortSignal): Promise<BugReportSnapshot> {
  const mode = bugReportMode(context)
  const journal = mode === 'anonymous' ? guestBugReportJournal : bugReportJournal
  const events = journal.snapshot(context)
  return platformCapabilities.kind === 'desktop'
    ? prepareNativeBugReport(nativeReportContext(context), events, mode)
    : prepareBrowserBugReport(events, mode, signal).then(diagnostics => ({ diagnostics }))
}

export function sendBugReport(context: string, snapshot: BugReportSnapshot, input: BugReportInput, signal: AbortSignal) {
  const mode = bugReportMode(context)
  if (platformCapabilities.kind === 'desktop') {
    if (!snapshot.snapshotId) throw new Error('BUG_REPORT_SNAPSHOT_MISSING')
    return submitNativeBugReport(nativeReportContext(context), snapshot.snapshotId, input, mode)
  }
  const request = { ...input, diagnostics: snapshot.diagnostics }
  if (new TextEncoder().encode(JSON.stringify(request)).length > 64 * 1024) {
    throw Object.assign(new Error('BUG_REPORT_BODY_TOO_LARGE'), { status: 413 })
  }
  return mode === 'anonymous'
    ? postAnonymousBugReport(request, signal)
    : postBugReport(request, signal, context.slice(context.lastIndexOf(':') + 1))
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
