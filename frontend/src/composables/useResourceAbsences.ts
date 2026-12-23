import { onScopeDispose, watch } from 'vue'

/** Refresh only the visible resource/range selection, with bounded request fan-out. */
export function useResourceAbsences(
  selection: () => { ids: number[]; from: string; to: string; scope: string },
  clear: () => void,
  load: (id: number, from: string, to: string, signal: AbortSignal) => Promise<unknown>,
): void {
  let timer: ReturnType<typeof setTimeout> | undefined
  let controller: AbortController | undefined
  function cancel() {
    if (timer !== undefined) clearTimeout(timer)
    timer = undefined
    controller?.abort()
  }
  watch(() => JSON.stringify(selection()), serialized => {
    cancel()
    clear()
    const { ids, from, to } = JSON.parse(serialized) as ReturnType<typeof selection>
    if (!from || !to || ids.length === 0) return
    const own = new AbortController()
    controller = own
    timer = setTimeout(() => {
      timer = undefined
      let next = 0
      async function worker() {
        while (!own.signal.aborted && next < ids.length) {
          const id = ids[next++]!
          try { await load(id, from, to, own.signal) } catch { /* Other resources can still load. */ }
        }
      }
      void Promise.allSettled(Array.from({ length: Math.min(4, ids.length) }, worker))
    }, 300)
  }, { immediate: true })
  onScopeDispose(cancel)
}
