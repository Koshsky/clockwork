import type { BugReportDiagnostics, BugReportEvent, BugReportMode, BugReportReceipt, BugReportRequest } from '@/bugReports/types'

export const getNativeBugReportContext = (_mode?: BugReportMode): string | null => null

export async function prepareNativeBugReport(_contextId: string, _events: BugReportEvent[], _mode?: BugReportMode): Promise<{ snapshotId: string; diagnostics: BugReportDiagnostics }> {
  throw new Error('BUG_REPORT_UNAVAILABLE')
}

export async function submitNativeBugReport(_contextId: string, _snapshotId: string, _request: Omit<BugReportRequest, 'diagnostics'>, _mode?: BugReportMode): Promise<BugReportReceipt> {
  throw new Error('BUG_REPORT_UNAVAILABLE')
}
