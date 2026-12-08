<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { AppIcon } from '@/components/common/AppIcon'
import { readNativeIssueRecords } from '@/diagnostics/native'
import { guestWebDiagnostics, webDiagnostics } from '@/diagnostics/web'
import { t } from '@/i18n'
import { platformCapabilities } from '@/platform/context'
import { useAuthStore } from '@/store'
import { githubIssueUrl } from './issueLink'

const auth = useAuthStore()
const route = useRoute()
const platform = platformCapabilities.kind
const electronVersion = ref<string>()

onMounted(async () => {
  if (platform !== 'desktop') return
  try {
    electronVersion.value = (await window.erpDesktop?.appVersion())?.electron
  } catch { /* The issue link works without runtime metadata. */ }
})

function issueUrl() {
  const signedIn = auth.isAuthenticated && route.name !== 'login'
  const history = platform === 'web' ? (signedIn ? webDiagnostics : guestWebDiagnostics).snapshot() : undefined
  return githubIssueUrl({
    platform,
    userAgent: navigator.userAgent,
    frontendVersion: __APP_VERSION__,
    backendVersion: history?.backend_version,
    electronVersion: electronVersion.value,
    records: history?.records ?? readNativeIssueRecords(signedIn),
  })
}

const href = computed(issueUrl)

function refreshLink(event: MouseEvent) {
  // Refresh the time window without delaying the browser's native link activation.
  const link = event.currentTarget as HTMLAnchorElement
  link.href = issueUrl()
}
</script>

<template>
  <a
    class="bug-report-trigger"
    :href="href"
    target="_blank"
    rel="noopener noreferrer"
    :aria-label="t('bugReports.title')"
    :title="t('bugReports.openOnGitHub')"
    @click="refreshLink"
    @auxclick="refreshLink"
  >
    <AppIcon name="bug" :size="17" />
  </a>
</template>

<style scoped>
.bug-report-trigger {
  position: fixed;
  right: 0;
  inset-block-end: max(52px, env(safe-area-inset-bottom));
  z-index: var(--z-bug-report-trigger);
  display: grid;
  place-items: center;
  inline-size: 30px;
  block-size: 30px;
  padding: 0;
  border: 1px solid currentColor;
  border-right: 0;
  border-radius: 7px 0 0 7px;
  background: var(--ui-warning-soft);
  color: var(--ui-warning);
  box-shadow: var(--ui-shadow-md);
  box-shadow: -2px 3px 9px light-dark(rgb(15 23 42 / 14%), rgb(0 0 0 / 42%));
  cursor: pointer;
}
.bug-report-trigger:hover { background: color-mix(in srgb, var(--ui-warning-soft) 90%, var(--ui-warning)); }
.bug-report-trigger:focus-visible { outline: 2px solid var(--ui-accent); outline-offset: -2px; }
@media (any-pointer: coarse) {
  .bug-report-trigger::before {
    content: '';
    position: absolute;
    right: 0;
    top: 50%;
    inline-size: 44px;
    block-size: 44px;
    transform: translateY(-50%);
  }
}
@media print {
  .bug-report-trigger { display: none; }
}
</style>
