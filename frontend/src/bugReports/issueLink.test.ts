import { afterEach, expect, it } from 'vitest'
import { setAppLocale } from '@/i18n'
import type { WebDiagnosticRecord } from '@/diagnostics/history'
import { githubIssueUrl } from './issueLink'

const now = 1_800_000_000_000
const record = (overrides: Partial<WebDiagnosticRecord> = {}): WebDiagnosticRecord => ({
  kind: 'api', failure: 'server_error', first_seen: now - 100, last_seen: now - 10, count: 99,
  diagnostic: { event: 'http-network', error_code: 'internal-secret', request_id: 'a'.repeat(32), status: 503 },
  ...overrides,
})
afterEach(() => setAppLocale('ru'))

it('prepares editable headings and only includes reviewed diagnostic fields', () => {
  setAppLocale('en')
  const url = new URL(githubIssueUrl({
    platform: 'web',
    userAgent: 'Mozilla/5.0 (Windows NT 10.0) Chrome/141.0.0.0 Private-Canary',
    frontendVersion: '2.4.0',
    backendVersion: 'https://private-canary.invalid',
    records: [
      record(), record({ failure: 'timeout', last_seen: now - 1000 * 60 * 16 }),
      record({ failure: 'conflict', last_seen: now + 1 }),
      record({ failure: 'private-value' as WebDiagnosticRecord['failure'] }),
    ],
  }, now))
  expect(url.origin + url.pathname).toBe('https://github.com/Koshsky/clockwork/issues/new')
  expect(url.searchParams.get('title')).toBe('Bug in Clockwork')
  const body = url.searchParams.get('body')!
  for (const text of ['What went wrong?', 'Steps to reproduce', 'Expected result', 'Actual result', 'Diagnostics',
    'Clockwork: 2.4.0', 'OS: Windows', 'Browser: Chromium 141', '`server_error` (HTTP 503)']) {
    expect(body).toContain(text)
  }
  expect(body).not.toMatch(/canary|secret|a{32}|timeout|conflict|private-value|1800000000000/i)
})

it('keeps the Russian desktop link short and omits the Chromium user-agent tail', () => {
  setAppLocale('ru')
  const url = new URL(githubIssueUrl({
    platform: 'desktop', userAgent: 'Macintosh Chrome/140.0.1.0 secret', frontendVersion: '2.4.0',
    backendVersion: '1.8.1', electronVersion: '40.1.2',
    records: Array.from({ length: 50 }, (_, index) => record({ last_seen: now - index })),
  }, now))
  expect(url.href.length).toBeLessThanOrEqual(1600)
  const body = url.searchParams.get('body')!
  expect(body).toContain('Шаги воспроизведения')
  expect(body).toContain('- ОС: macOS')
  expect(body).toContain('- Electron: 40')
  expect(body).toContain('- Версия сервера: 1.8.1')
  expect(body).toContain('`server_error`')
  expect(body.match(/`server_error`/g)!.length).toBeLessThanOrEqual(8)
  expect(body).not.toMatch(/Chromium|secret|40\.1\.2/)
})
