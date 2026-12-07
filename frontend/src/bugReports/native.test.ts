import { afterEach, expect, it, vi } from 'vitest'
import { resetApiUrl, setApiUrl } from '@/config'
import { desktopSessionState } from '@/session/desktop'
import { getNativeBugReportContext, submitNativeBugReport } from './native'

vi.mock('@/platform/context', () => ({ platformCapabilities: { kind: 'desktop', serverSelection: true } }))
vi.mock('@/session/desktop', () => ({ desktopSessionState: { value: null } }))

afterEach(() => {
  desktopSessionState.value = null
  resetApiUrl()
  vi.unstubAllGlobals()
})

it.each([
  { mode: 'authenticated', sessionMode: 'online', user: { id: 7, username: 'operator' } },
  { mode: 'anonymous', sessionMode: 'signedOut', user: null },
] as const)('blocks $mode report dispatch until native server selection catches up', ({ mode, sessionMode, user }) => {
  const request = vi.fn()
  vi.stubGlobal('window', { erpDesktop: { bugReports: { request } } })
  expect(setApiUrl('https://ERP.example:443/', false)).toBe(true)
  desktopSessionState.value = {
    server: 'https://erp.example/api/v1', user, mode: sessionMode, contextId: 'original',
    expiresAt: 0, persistent: false, needsLogin: false, offlineAvailable: false, revision: 1,
  }
  expect(getNativeBugReportContext(mode)).toBe('original')

  expect(setApiUrl('https://next.example', false)).toBe(true)
  expect(getNativeBugReportContext(mode)).toBeNull()
  expect(() => submitNativeBugReport('original', 'snapshot', {
    client_report_id: 'report', description: 'Old draft', steps: 'Open settings',
  }, mode)).toThrow('BUG_REPORT_CONTEXT_CHANGED')
  expect(request).not.toHaveBeenCalled()

  desktopSessionState.value = { ...desktopSessionState.value, server: 'https://next.example/api/v1', contextId: 'next', revision: 2 }
  expect(getNativeBugReportContext(mode)).toBe('next')
})
