import { onScopeDispose, ref } from 'vue'
import { useAuthStore } from '@/store'
import { subscribeEpoch } from '@/sessionSync'
import { platformCapabilities } from '@/platform/context'
import { bugReportContext } from '@/store/data/bugReports'

export function useBugReportContext() {
  const auth = useAuthStore()
  const revision = ref(0)
  if (platformCapabilities.kind === 'web') {
    const unsubscribe = subscribeEpoch(() => { revision.value++ })
    onScopeDispose(unsubscribe)
  }
  return () => {
    void revision.value
    return bugReportContext(auth.isAuthenticated ? auth.user?.id : undefined)
  }
}
