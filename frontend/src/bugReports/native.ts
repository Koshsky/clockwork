import { currentLocale } from '@/i18n'
import { API_PREFIX, getApiUrl, normalizeServerToApiUrl } from '@/config'
import { desktopSessionState } from '@/session/desktop'
import type { BugReportDiagnostics, BugReportEvent, BugReportMode, BugReportReceipt, BugReportRequest } from './types'

interface PreparedReport {
  snapshotId: string
  diagnostics: BugReportDiagnostics
}

interface PrepareRequest {
  action: 'prepare' | 'prepareAnonymous'
  contextId: string
  events: BugReportEvent[]
  viewportWidth: number
  viewportHeight: number
}

interface SubmitRequest {
  action: 'submit' | 'submitAnonymous'
  contextId: string
  snapshotId: string
  clientReportId: string
  description: string
  steps: string
  locale: 'ru' | 'en'
}

type Reply<T> = { ok: true; value: T } | { ok: false; error: string; status?: number }

export interface NativeBugReportBridge {
  request(request: PrepareRequest): Promise<Reply<PreparedReport>>
  request(request: SubmitRequest): Promise<Reply<BugReportReceipt>>
}

export class NativeBugReportError extends Error {
  constructor(readonly code: string, readonly status?: number) {
    super(code)
  }
}

export function getNativeBugReportContext(mode: BugReportMode = 'authenticated'): string | null {
  const session = desktopSessionState.value
  if (!session?.server) return null
  const configured = getApiUrl()
  if (configured && configured !== API_PREFIX) {
    const server = normalizeServerToApiUrl(configured)
    if (!server || new URL(server).origin + API_PREFIX !== session.server) return null
  }
  const signedOut = session.mode === 'signedOut'
  if (mode === 'anonymous') return signedOut ? session.contextId : null
  return session.user && !signedOut ? session.contextId : null
}

function assertNativeContext(contextId: string, mode: BugReportMode) {
  if (getNativeBugReportContext(mode) !== contextId) throw new NativeBugReportError('BUG_REPORT_CONTEXT_CHANGED')
}

function nativeBridge(contextId: string, mode: BugReportMode) {
  assertNativeContext(contextId, mode)
  const bridge = window.erpDesktop?.bugReports
  if (!bridge) throw new NativeBugReportError('BUG_REPORT_UNAVAILABLE')
  return bridge
}

async function readReply<T>(contextId: string, mode: BugReportMode, result: Promise<Reply<T>>, failureCode: string): Promise<T> {
  const reply = await result.catch(() => null)
  assertNativeContext(contextId, mode)
  if (!reply) throw new NativeBugReportError(failureCode)
  if (!reply.ok) throw new NativeBugReportError(reply.error, reply.status)
  return reply.value
}

export function prepareNativeBugReport(contextId: string, events: BugReportEvent[], mode: BugReportMode = 'authenticated'): Promise<PreparedReport> {
  return readReply(contextId, mode, nativeBridge(contextId, mode).request({
    action: mode === 'anonymous' ? 'prepareAnonymous' : 'prepare',
    contextId, events, viewportWidth: window.innerWidth, viewportHeight: window.innerHeight,
  }), 'BUG_REPORT_UNAVAILABLE')
}

export function submitNativeBugReport(contextId: string, snapshotId: string, request: Omit<BugReportRequest, 'diagnostics'>, mode: BugReportMode = 'authenticated'): Promise<BugReportReceipt> {
  return readReply(contextId, mode, nativeBridge(contextId, mode).request({
    action: mode === 'anonymous' ? 'submitAnonymous' : 'submit',
    contextId, snapshotId, clientReportId: request.client_report_id,
    description: request.description, steps: request.steps, locale: currentLocale(),
  }), 'BUG_REPORT_SEND_UNCONFIRMED')
}
