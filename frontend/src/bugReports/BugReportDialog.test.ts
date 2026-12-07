// @vitest-environment jsdom
import { createApp, nextTick, ref } from 'vue'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { setAppLocale, t } from '@/i18n'
import BugReportDialog from './BugReportDialog.vue'
import { type BugReportInput } from '@/store/data/bugReports'

const service = vi.hoisted(() => ({ prepare: vi.fn(), send: vi.fn() }))
vi.mock('@/store/data/bugReports', () => ({
  MAX_REPORT_DESCRIPTION: 2000, MAX_REPORT_STEPS: 4000,
  prepareBugReport: service.prepare, sendBugReport: service.send,
  bugReportError: (error: unknown) => error,
}))
vi.mock('@/platform/context', () => ({ platformCapabilities: { kind: 'web' } }))
const context = ref<string | null>('author:epoch1')
vi.mock('./useBugReportContext', () => ({ useBugReportContext: () => () => context.value }))

const trigger = () => document.querySelector<HTMLButtonElement>('.bug-report-trigger')!
const form = () => document.querySelector('form')!
const fields = () => Array.from(form().querySelectorAll('textarea'))
const dialog = () => document.querySelector('[role=dialog]')
const snapshot = { diagnostics: { schema: 1, platform: 'web', events: [] } }
let unmount = () => {}

function write(field: HTMLTextAreaElement, value: string) {
  field.value = value
  field.dispatchEvent(new Event('input'))
}

async function submit() {
  form().dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))
  await nextTick()
}

async function fill() {
  trigger().focus()
  trigger().click()
  await nextTick()
  const [description, steps] = fields()
  write(description, '  An error occurred.  ')
  write(steps, '1. Visit planner\n2. Open resource panel')
  await nextTick()
}

beforeEach(() => {
  context.value = 'author:epoch1'
  service.prepare.mockReset().mockResolvedValue(snapshot)
  service.send.mockReset()
  setAppLocale('ru')
  const host = document.createElement('div')
  document.body.append(host)
  const app = createApp(BugReportDialog)
  app.mount(host)
  unmount = () => app.unmount()
})
afterEach(() => {
  unmount()
  document.body.replaceChildren()
})

it('keeps the same launcher when signing in and only offers submission with a session', async () => {
  context.value = null
  await nextTick()
  const launcher = trigger()
  launcher.click()
  await nextTick()

  expect(dialog()?.textContent).toContain(t('bugReports.signInRequired'))
  expect(dialog()?.querySelector('form')).toBeNull()
  expect(service.prepare).not.toHaveBeenCalled()
  expect(service.send).not.toHaveBeenCalled()

  context.value = 'author:epoch2'
  await nextTick()
  expect(trigger()).toBe(launcher)
  expect(dialog()).toBeNull()
  launcher.click()
  await nextTick()
  expect(fields()).toHaveLength(2)
})

it('only sends on explicit submission with both fields, coalesces repeats, and retries the frozen report', async () => {
  let reject!: (error: Error) => void
  service.send.mockImplementationOnce(() => new Promise((_resolve, fail) => { reject = fail }))

  trigger().click()
  await nextTick()
  expect(dialog()?.getAttribute('aria-label')).toBe(t('bugReports.title'))
  expect(document.body.textContent).toContain(t('bugReports.attachment'))
  expect(service.prepare).not.toHaveBeenCalled()
  await submit()
  expect(service.send).not.toHaveBeenCalled()

  await fill()
  await submit()
  await submit()
  expect(service.send).toHaveBeenCalledTimes(1)
  const body: BugReportInput = service.send.mock.calls[0]![2]
  expect(body).toMatchObject({ description: 'An error occurred.', steps: '1. Visit planner\n2. Open resource panel' })

  reject(new Error('sensitive raw data'))
  await nextTick()
  await nextTick()
  expect(fields().every(field => field.readOnly)).toBe(true)
  expect(dialog()?.textContent).toContain(t('bugReports.sendError'))
  expect(dialog()?.textContent).not.toContain('sensitive raw data')

  service.send.mockResolvedValueOnce({ id: 8, number: 'CW-8' })
  await submit()
  await nextTick()
  expect(service.prepare).toHaveBeenCalledTimes(1)
  expect(service.send.mock.calls[1]?.[1]).toBe(snapshot)
  expect(service.send.mock.calls[1]?.[2]).toBe(body)
  expect(dialog()?.textContent).toContain(t('bugReports.receipt', { number: 'CW-8' }))
})

it('clears a draft and ignores a pending receipt when the account context changes', async () => {
  let finish!: (value: { id: number; number: string }) => void
  service.send.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
  await fill()
  await submit()
  context.value = 'different author:epoch2'
  finish({ id: 8, number: 'CW-8' })
  await nextTick()

  expect(dialog()).toBeNull()
  expect(service.send.mock.calls[0]?.[3].aborted).toBe(true)
  trigger().click()
  await nextTick()
  expect(fields().map(field => field.value)).toEqual(['', ''])
  expect(dialog()?.textContent).not.toContain('CW-8')
})
