export type BugReportMode = 'anonymous' | 'authenticated'

export const BUG_REPORT_ROUTES = [
  'planner', 'projects', 'processes', 'resources', 'timesheet', 'employees',
  'users', 'structure', 'auto-create', 'permissions', 'audit', 'profile',
  'system-settings', 'bug-reports', 'login',
] as const

export interface BugReportEvent {
  at: number
  kind: 'error' | 'navigation' | 'action'
  code: string
  route?: string
  status?: number
  request_id?: string
  count?: number
}

export interface BugReportDiagnostics {
  schema: 1
  platform: 'web' | 'desktop'
  frontend_version?: string
  backend_version?: string
  os?: string
  browser?: string
  runtime_version?: string
  architecture?: string
  memory_mib?: number
  viewport_width?: number
  viewport_height?: number
  events: BugReportEvent[]
}

export interface BugReportRequest {
  client_report_id: string
  description: string
  steps: string
  diagnostics: BugReportDiagnostics
}

export interface BugReportReceipt {
  id: number
  number: string
}

export interface BugReportSummary extends BugReportReceipt {
  author_id?: number | null
  author_name?: string
  anonymous?: boolean
  created_at: string
  description: string
}

export interface BugReportDetail extends BugReportSummary {
  steps: string
  diagnostics: BugReportDiagnostics
}

export interface BugReportPage {
  items: BugReportSummary[]
  total: number
}
