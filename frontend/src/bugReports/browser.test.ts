// @vitest-environment jsdom
import { afterEach, expect, it, vi } from 'vitest'
import { guestWebDiagnostics, resetWebDiagnostics, webDiagnostics } from '@/diagnostics/web'
import { readBugReportBackendVersion } from '@/store/data/adapters/bugReportRequests'
import { prepareBrowserBugReport } from './browser'

const session = vi.hoisted(() => ({ epoch: 'one' }))
vi.mock('@/sessionSync', () => ({ sessionEpoch: () => session.epoch }))
vi.mock('@/store/data/adapters/bugReportRequests', () => ({ readBugReportBackendVersion: vi.fn() }))

const readVersion = vi.mocked(readBugReportBackendVersion).mockResolvedValue(undefined)
const signal = () => new AbortController().signal

function delayVersion() {
  let resolve!: (version: string) => void
  const promise = new Promise<string>(deliver => { resolve = deliver })
  return { promise, resolve }
}

afterEach(() => {
  session.epoch = 'one'
  readVersion.mockReset().mockResolvedValue(undefined)
  resetWebDiagnostics()
})

it('includes public errors in a guest snapshot without using the account journal', async () => {
  webDiagnostics.capture('pdf')
  guestWebDiagnostics.capture('api', {
    response: { status: 401, data: { error: { code: 'INVALID_CREDENTIALS', message: 'private value' } } },
    config: { data: { username: 'private username', password: 'private password' } },
  })
  const guest = await prepareBrowserBugReport([], 'anonymous', signal())
  expect(guest.events).toEqual([expect.objectContaining({ kind: 'error', code: 'unauthorized', status: 401 })])
  expect(JSON.stringify(guest)).not.toContain('private')
  const authenticated = await prepareBrowserBugReport([], 'authenticated', signal())
  expect(authenticated.events.map(event => event.code)).toEqual(['pdf'])
})

it('excludes late public requests once the browser context changes', async () => {
  const prior = guestWebDiagnostics.contextToken()
  guestWebDiagnostics.capture('api', { response: { status: 401 } })
  session.epoch = 'two'
  guestWebDiagnostics.capture('api', { response: { status: 403 } }, undefined, prior)
  expect((await prepareBrowserBugReport([], 'anonymous', signal())).events).toEqual([])
})

it('recovers missing backend metadata during preparation and keeps guest and account metadata separate', async () => {
  webDiagnostics.rememberBackendVersion('1.6.0')
  const attempt = signal()
  readVersion.mockResolvedValueOnce('v1.7.0')
  expect((await prepareBrowserBugReport([], 'anonymous', attempt)).backend_version).toBe('1.7.0')
  expect(readVersion).toHaveBeenCalledExactlyOnceWith(attempt)
  expect((await prepareBrowserBugReport([], 'anonymous', signal())).backend_version).toBe('1.7.0')
  expect((await prepareBrowserBugReport([], 'authenticated', signal())).backend_version).toBe('1.6.0')
  expect(readVersion).toHaveBeenCalledTimes(1)
})

it('continues preparing the report when backend metadata is unavailable', async () => {
  const attempt = signal()
  readVersion.mockRejectedValueOnce(new Error('Metadata request failed'))
  expect((await prepareBrowserBugReport([], 'authenticated', attempt)).backend_version).toBe('unknown')
  expect(readVersion).toHaveBeenCalledExactlyOnceWith(attempt)
})

it('discards a backend metadata response from a previous browser context', async () => {
  const metadata = delayVersion()
  readVersion.mockReturnValueOnce(metadata.promise)
  const pending = prepareBrowserBugReport([], 'anonymous', signal())
  session.epoch = 'two'
  metadata.resolve('1.7.0')
  await expect(pending).rejects.toMatchObject({ code: 'BUG_REPORT_CONTEXT_CHANGED' })
  expect(guestWebDiagnostics.snapshot().backend_version).toBe('unknown')
})

it('does not remember metadata after report preparation is aborted', async () => {
  const controller = new AbortController(), metadata = delayVersion()
  readVersion.mockReturnValueOnce(metadata.promise)
  const pending = prepareBrowserBugReport([], 'authenticated', controller.signal)
  controller.abort()
  metadata.resolve('1.7.0')
  await expect(pending).rejects.toMatchObject({ name: 'AbortError' })
  expect(webDiagnostics.snapshot().backend_version).toBe('unknown')
})
