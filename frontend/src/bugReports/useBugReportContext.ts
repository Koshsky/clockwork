import { onScopeDispose, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useAuthStore } from '@/store'
import { subscribeEpoch } from '@/sessionSync'
import { platformCapabilities } from '@/platform/context'
import { bugReportContext, bugReportMode } from '@/store/data/bugReports'
import { guestBugReportJournal } from './journal'

export function useBugReportContext(allowGuest = false) {
  const auth = useAuthStore()
  const revision = ref(0)
  if (platformCapabilities.kind === 'web') {
    const unsubscribe = subscribeEpoch(() => { revision.value++ })
    onScopeDispose(unsubscribe)
  }
  const currentContext = () => {
    void revision.value
    if (allowGuest) void auth.loading // A failed sign-in also advances the browser epoch.
    if (auth.isAuthenticated && !auth.user?.id) return null
    return bugReportContext(auth.isAuthenticated ? auth.user?.id : undefined, allowGuest)
  }

  if (allowGuest) {
    const route = useRoute()
    watch([currentContext, () => route.name], ([context, name]) => {
      if (!context || bugReportMode(context) !== 'anonymous') {
        guestBugReportJournal.reset(null)
        return
      }
      if (name === 'login') guestBugReportJournal.record(context, 'navigation', name)
    }, { immediate: true })
    onScopeDispose(() => guestBugReportJournal.reset(null))
  }
  return currentContext
}
