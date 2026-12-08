import type { WebDiagnosticRecord, WebFailure } from '@/diagnostics/history'
import { t } from '@/i18n'

const ISSUE_URL = 'https://github.com/Koshsky/clockwork/issues/new'
const MAX_EVENTS = 8
const RECENT_WINDOW_MS = 15 * 60 * 1000
// Keep headroom for the sign-in redirect, which encodes this URL again.
const MAX_ISSUE_URL_LENGTH = 1600
const publicFailures: Record<WebFailure, true> = {
  component: true, window: true, promise: true, chunk: true, navigation: true, pdf: true,
  timeout: true, network_or_cors: true, unauthorized: true, forbidden: true, conflict: true,
  server_error: true, http_error: true, unexpected: true,
}

const browsers = [
  ['Edge', /Edg(?:A|iOS)?\/(\d{1,6})\./],
  ['Opera', /OPR\/(\d{1,6})\./],
  ['Firefox', /(?:Firefox|FxiOS)\/(\d{1,6})\./],
  ['Chromium', /(?:Chrome|CriOS|Chromium)\/(\d{1,6})\./],
  ['Safari', /Version\/(\d{1,6})\.[^ ]* .*Safari\//],
] as const
const operatingSystems = [
  ['iOS', /iPhone|iPad|iPod/], ['Android', /Android/], ['Windows', /Windows/],
  ['macOS', /Macintosh|Mac OS X/], ['Linux', /Linux/],
] as const

function browserVersion(userAgent: string) {
  for (const [browser, pattern] of browsers) {
    const version = pattern.exec(userAgent)?.[1]
    if (version) return `${browser} ${version}`
  }
  return undefined
}

function releaseVersion(value?: string) {
  return value && /^(dev|\d{1,6}\.\d{1,6}\.\d{1,6})$/.test(value) ? value : undefined
}

interface IssueDiagnostics {
  platform: 'web' | 'desktop'
  userAgent: string
  frontendVersion?: string
  backendVersion?: string
  electronVersion?: string
  records?: readonly WebDiagnosticRecord[]
}

export function githubIssueUrl(diagnostics: IssueDiagnostics, now = Date.now()) {
  const url = new URL(ISSUE_URL)
  url.searchParams.set('title', t('bugReports.issueTitle'))
  const template = [
    `<!-- ${t('bugReports.publicNotice')} -->`,
    `### ${t('bugReports.description')}`,
    `### ${t('bugReports.steps')}\n\n1. `,
    `### ${t('bugReports.expected')}`,
    `### ${t('bugReports.actual')}`,
    `### ${t('bugReports.diagnostics')}`,
  ].join('\n\n')
  const { platform, userAgent, frontendVersion, backendVersion, electronVersion, records = [] } = diagnostics
  const lines: string[] = []
  function include(label: string, value?: string) {
    if (value) lines.push(`- ${label}: ${value}`)
  }
  include(t('bugReports.fields.platform'), t(`bugReports.platform.${platform}`))
  include('Clockwork', releaseVersion(frontendVersion))
  include(t('bugReports.fields.backend'), releaseVersion(backendVersion))
  include(t('bugReports.fields.os'), operatingSystems.find(([, pattern]) => pattern.test(userAgent))?.[0])
  if (platform === 'desktop') include('Electron', releaseVersion(electronVersion)?.split('.')[0])
  else include(t('bugReports.fields.browser'), browserVersion(userAgent))
  url.searchParams.set('body', `${template}\n\n${lines.join('\n')}`)

  const errors = [...records]
    .filter(record => Number.isSafeInteger(record.last_seen) && record.last_seen <= now &&
      record.last_seen >= now - RECENT_WINDOW_MS && Object.prototype.hasOwnProperty.call(publicFailures, record.failure))
    .sort((a, b) => b.last_seen - a.last_seen)
    .slice(0, MAX_EVENTS)
  const events: string[] = []
  for (const { failure, diagnostic } of errors) {
    const { status } = diagnostic
    const http = status != null && Number.isInteger(status) && status >= 400 && status <= 599 ? ` (HTTP ${status})` : ''
    events.push(`- \`${failure}\`${http}`)
    const body = `${template}\n\n${lines.join('\n')}\n\n${t('bugReports.events')}\n${events.join('\n')}`
    const candidate = new URL(url.href)
    candidate.searchParams.set('body', body)
    if (candidate.href.length > MAX_ISSUE_URL_LENGTH) break
    url.searchParams.set('body', body)
  }
  return url.href
}
