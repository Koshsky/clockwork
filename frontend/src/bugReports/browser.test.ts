// @vitest-environment jsdom
import { afterEach, expect, it, vi } from 'vitest'
import { guestWebDiagnostics, resetWebDiagnostics, webDiagnostics } from '@/diagnostics/web'
import { prepareBrowserBugReport } from './browser'

const session = vi.hoisted(() => ({ epoch: 'one' }))
vi.mock('@/sessionSync', () => ({ sessionEpoch: () => session.epoch }))

afterEach(() => {
  session.epoch = 'one'
  resetWebDiagnostics()
})

it('includes public errors in a guest snapshot without using the account journal', () => {
  webDiagnostics.capture('pdf')
  guestWebDiagnostics.capture('api', {
    response: { status: 401, data: { error: { code: 'INVALID_CREDENTIALS', message: 'private value' } } },
    config: { data: { username: 'private username', password: 'private password' } },
  })
  const guest = prepareBrowserBugReport([], 'anonymous')
  expect(guest.events).toEqual([expect.objectContaining({ kind: 'error', code: 'unauthorized', status: 401 })])
  expect(JSON.stringify(guest)).not.toContain('private')
  expect(prepareBrowserBugReport([], 'authenticated').events.map(event => event.code)).toEqual(['pdf'])
})

it('excludes late public requests once the browser context changes', () => {
  const prior = guestWebDiagnostics.contextToken()
  guestWebDiagnostics.capture('api', { response: { status: 401 } })
  session.epoch = 'two'
  guestWebDiagnostics.capture('api', { response: { status: 403 } }, undefined, prior)
  expect(prepareBrowserBugReport([], 'anonymous').events).toEqual([])
})
