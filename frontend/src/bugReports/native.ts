import { currentLocale } from '@/i18n'
import { desktopSessionState } from '@/session/desktop'
import type { BugReportDiagnostics, BugReportEvent, BugReportReceipt, BugReportRequest } from './types'

interface PreparedReport {
  snapshotId: string
  diagnostics: BugReportDiagnostics
}

interface PrepareRequest {
  action: 'prepare'
  contextId: string
  events: BugReportEvent[]
  viewportWidth: number
  viewportHeight: number
}

interface SubmitRequest {
  action: 'submit'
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

export function getNativeBugReportContext(): string | null {
  const session = desktopSessionState.value
  return session?.user && session.mode !== 'signedOut' ? session.contextId : null
}

function assertNativeContext(contextId: string) {
  if (getNativeBugReportContext() !== contextId) throw new NativeBugReportError('BUG_REPORT_CONTEXT_CHANGED')
}

function nativeBridge(contextId: string) {
  assertNativeContext(contextId)
  const bridge = window.erpDesktop?.bugReports
  if (!bridge) throw new NativeBugReportError('BUG_REPORT_UNAVAILABLE')
  return bridge
}

async function readReply<T>(contextId: string, result: Promise<Reply<T>>, failureCode: string): Promise<T> {
  const reply = await result.catch(() => null)
  assertNativeContext(contextId)
  if (!reply) throw new NativeBugReportError(failureCode)
  if (!reply.ok) throw new NativeBugReportError(reply.error, reply.status)
  return reply.value
}

export function prepareNativeBugReport(contextId: string, events: BugReportEvent[]): Promise<PreparedReport> {
  return readReply(contextId, nativeBridge(contextId).request({
    action: 'prepare', contextId, events, viewportWidth: window.innerWidth, viewportHeight: window.innerHeight,
  }), 'BUG_REPORT_UNAVAILABLE')
}

export function submitNativeBugReport(contextId: string, snapshotId: string, request: Omit<BugReportRequest, 'diagnostics'>): Promise<BugReportReceipt> {
  return readReply(contextId, nativeBridge(contextId).request({
    action: 'submit', contextId, snapshotId, clientReportId: request.client_report_id,
    description: request.description, steps: request.steps, locale: currentLocale(),
  }), 'BUG_REPORT_SEND_UNCONFIRMED')
}
