import { afterEach, expect, it, vi } from 'vitest'
import { effectScope, nextTick, ref } from 'vue'
import { useResourceAbsences } from './useResourceAbsences'

afterEach(() => vi.useRealTimers())

it('bounds requests to visible resources, cancels changed ranges and does not skip resources beyond the first page', async () => {
  vi.useFakeTimers()
  const selection = ref({ ids: Array.from({ length: 60 }, (_, i) => i + 1), from: '2026-01-01', to: '2026-01-07', scope: 'one' })
  const scope = effectScope(), clear = vi.fn()
  const finish: Array<() => void> = []
  const load = vi.fn((_id: number, _from: string, _to: string, signal: AbortSignal) => new Promise<void>(resolve => {
    finish.push(resolve)
    signal.addEventListener('abort', () => resolve(), { once: true })
  }))
  scope.run(() => useResourceAbsences(() => selection.value, clear, load))
  await vi.advanceTimersByTimeAsync(300)
  expect(load.mock.calls.map(call => call[0])).toEqual([1, 2, 3, 4])
  selection.value = { ids: [59, 60], from: '2026-01-08', to: '2026-01-14', scope: 'one' }
  await nextTick()
  expect(load.mock.calls.slice(0, 4).every(call => call[3].aborted)).toBe(true)
  await vi.advanceTimersByTimeAsync(300)
  expect(load.mock.calls.slice(4).map(call => call.slice(0, 3))).toEqual([[59, '2026-01-08', '2026-01-14'], [60, '2026-01-08', '2026-01-14']])
  expect(clear).toHaveBeenCalledTimes(2)
  scope.stop()
  expect(load.mock.calls.every(call => call[3].aborted)).toBe(true)
  finish.forEach(done => done())
})

it('continues past failed visible-resource requests and processes every resource', async () => {
  vi.useFakeTimers()
  const scope = effectScope()
  const load = vi.fn(async (id: number) => { if (id === 1) throw Error('unavailable') })
  scope.run(() => useResourceAbsences(() => ({ ids: [1, 2, 3, 4, 5, 6], from: 'a', to: 'b', scope: 'one' }), () => {}, load))
  await vi.advanceTimersByTimeAsync(300)
  expect(load.mock.calls.map(call => call[0]).sort()).toEqual([1, 2, 3, 4, 5, 6])
  scope.stop()
})
