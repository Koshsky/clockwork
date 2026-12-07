import type { BugReportDiagnostics, BugReportEvent, BugReportReceipt, BugReportRequest } from '@/bugReports/types'

export const getNativeBugReportContext = (): string | null => null

export async function prepareNativeBugReport(_contextId: string, _events: BugReportEvent[]): Promise<{ snapshotId: string; diagnostics: BugReportDiagnostics }> {
  throw new Error('BUG_REPORT_UNAVAILABLE')
}

export async function submitNativeBugReport(_contextId: string, _snapshotId: string, _request: Omit<BugReportRequest, 'diagnostics'>): Promise<BugReportReceipt> {
  throw new Error('BUG_REPORT_UNAVAILABLE')
}
