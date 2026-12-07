<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { AppIcon } from '@/components/common/AppIcon'
import { ModalForm } from '@/components/common/ModalForm'
import { t } from '@/i18n'
import {
  MAX_REPORT_DESCRIPTION, MAX_REPORT_STEPS, bugReportError, bugReportMode,
  prepareBugReport, sendBugReport, type BugReportInput, type BugReportSnapshot,
} from '@/store/data/bugReports'
import { platformCapabilities } from '@/platform/context'
import { useBugReportContext } from './useBugReportContext'

const currentContext = useBugReportContext(true)
const anonymous = computed(() => {
  const context = currentContext()
  return context ? bugReportMode(context) === 'anonymous' : false
})
const open = ref(false)
const busy = ref(false)
const description = ref('')
const steps = ref('')
const number = ref('')
const errorKey = ref('')
const done = ref<HTMLButtonElement>()
const input = computed(() => ({ description: description.value.trim(), steps: steps.value.trim() }))
const tooLong = computed(() => Array.from(input.value.description).length > MAX_REPORT_DESCRIPTION
  || Array.from(input.value.steps).length > MAX_REPORT_STEPS)
const invalid = computed(() => !input.value.description || !input.value.steps || tooLong.value
  || input.value.description.includes('\0') || input.value.steps.includes('\0'))

let controller: AbortController | undefined
let frozen: { input: BugReportInput; snapshot: BugReportSnapshot } | undefined
const retrying = ref(false)

function reset() {
  controller?.abort()
  controller = undefined
  frozen = undefined
  open.value = false
  busy.value = false
  retrying.value = false
  description.value = ''
  steps.value = ''
  number.value = ''
  errorKey.value = ''
}

watch(currentContext, reset, { flush: 'sync' })
onBeforeUnmount(reset)

function close() {
  if (busy.value) return
  if (number.value) reset()
  else open.value = false
}

function reportFailure(error: unknown): string {
  const { status, code } = bugReportError(error)
  if (code === 'BUG_REPORT_CONTEXT_CHANGED' || status === 401) return 'bugReports.sessionChanged'
  if (code === 'BUG_REPORT_OFFLINE' || code === 'ERR_NETWORK' || code === 'ECONNABORTED') return 'bugReports.offline'
  if (code === 'BUG_REPORT_INVALID' || status === 400 || status === 413) return 'bugReports.invalid'
  if (code === 'BUG_REPORT_BUSY' || status === 429) return 'bugReports.rateLimited'
  if (status === 404 || status === 405 || (code === 'BUG_REPORT_UNAVAILABLE' && !frozen)) return 'bugReports.unavailable'
  if (status === 403) return 'bugReports.forbidden'
  if (status === 409) return 'bugReports.conflict'
  return 'bugReports.sendError'
}

async function submit() {
  const context = currentContext()
  if (!context || busy.value || invalid.value || number.value) return
  if (navigator.onLine === false) {
    errorKey.value = 'bugReports.offline'
    return
  }
  const attempt = new AbortController()
  const isCurrent = () => controller === attempt && currentContext() === context
  const draft = input.value
  controller = attempt
  busy.value = true
  errorKey.value = ''
  try {
    if (!frozen) {
      const snapshot = await prepareBugReport(context, attempt.signal)
      if (!isCurrent()) return
      frozen = { input: { client_report_id: crypto.randomUUID(), ...draft }, snapshot }
    }
    const receipt = await sendBugReport(context, frozen.snapshot, frozen.input, attempt.signal)
    if (!isCurrent()) return
    number.value = receipt.number
    description.value = ''
    steps.value = ''
    frozen = undefined
    retrying.value = false
    await nextTick()
    done.value?.focus()
  } catch (error) {
    if (!isCurrent()) return
    errorKey.value = reportFailure(error)
    // An ambiguous outcome must reuse both the idempotency key and the original payload.
    // Once a prior attempt is uncertain, a later rejection cannot rule out its commit.
    const { status, code } = bugReportError(error)
    const rejected = [400, 401, 403, 404, 405, 409, 413, 429].includes(status ?? 0)
      || code === 'BUG_REPORT_INVALID' || code === 'BUG_REPORT_OFFLINE'
    if (!retrying.value && rejected) frozen = undefined
    retrying.value = Boolean(frozen)
  } finally {
    if (isCurrent()) {
      controller = undefined
      busy.value = false
    }
  }
}

function edit() {
  if (!retrying.value) errorKey.value = ''
}
</script>

<template>
  <button
    type="button"
    class="bug-report-trigger"
    :aria-label="t('bugReports.title')"
    aria-haspopup="dialog"
    @click="open = true"
  >
    <AppIcon name="bug" :size="17" />
  </button>

  <ModalForm :open="open" :title="t('bugReports.title')" max-width="540px"
    :close-disabled="busy" @close="close">
    <div v-if="!currentContext()" class="br-content">
      <p>{{ t('bugReports.serverRequired') }}</p>
    </div>

    <div v-else-if="number" class="br-content">
      <p class="br-receipt" role="status">{{ t('bugReports.receipt', { number }) }}</p>
      <div class="br-actions">
        <button ref="done" class="br-primary" type="button" @click="close">{{ t('common.close') }}</button>
      </div>
    </div>

    <form v-else class="br-content" :aria-busy="busy" @submit.prevent="submit">
      <label class="br-field">
        <span>{{ t('bugReports.description') }}</span>
        <textarea v-model="description" rows="3" required :maxlength="MAX_REPORT_DESCRIPTION * 2"
          :readonly="busy || retrying" :placeholder="t('bugReports.descriptionPlaceholder')" @input="edit" />
      </label>
      <label class="br-field">
        <span>{{ t('bugReports.steps') }}</span>
        <textarea v-model="steps" rows="3" required :maxlength="MAX_REPORT_STEPS * 2"
          :readonly="busy || retrying" :placeholder="t('bugReports.stepsPlaceholder')" @input="edit" />
      </label>
      <details class="br-diagnostics">
        <summary>{{ t('bugReports.attachment') }}</summary>
        <ul>
          <li>{{ t(anonymous ? 'bugReports.attachmentAnonymous' : 'bugReports.attachmentAccount') }}</li>
          <li>{{ t(platformCapabilities.kind === 'desktop' ? 'bugReports.attachmentDesktop' : 'bugReports.attachmentWeb') }}</li>
          <li>{{ t(anonymous ? 'bugReports.attachmentGuestEvents' : 'bugReports.attachmentEvents') }}</li>
        </ul>
      </details>
      <p v-if="tooLong" class="br-error" role="alert">
        {{ t('bugReports.textLimits', { description: MAX_REPORT_DESCRIPTION, steps: MAX_REPORT_STEPS }) }}
      </p>
      <p v-if="errorKey" class="br-error" role="alert">{{ t(errorKey) }}</p>
      <div class="br-actions">
        <button type="button" :disabled="busy" @click="close">{{ t('common.cancel') }}</button>
        <button class="br-primary" type="submit" :disabled="busy || invalid">
          {{ t(busy ? 'bugReports.sending' : retrying ? 'bugReports.retry' : 'bugReports.send') }}
        </button>
      </div>
    </form>
  </ModalForm>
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
.br-content {
  display: grid;
  gap: 14px;
  padding: 16px;
  max-height: calc(100dvh - 92px);
  overflow: auto;
  font-size: calc(14px * var(--ui-font-scale, 1));
  color: var(--ui-text);
}
.br-field { display: grid; gap: 6px; font-weight: 600; }
.br-field textarea {
  box-sizing: border-box;
  width: 100%;
  resize: vertical;
  min-height: 60px;
  max-height: 220px;
  padding: 10px 12px;
  border: 1px solid var(--ui-border-strong);
  border-radius: var(--ui-radius-sm);
  font: inherit;
  font-weight: 400;
  color: var(--ui-text);
  background: var(--ui-surface);
}
.br-field textarea:focus { outline: 2px solid var(--ui-accent); outline-offset: -1px; }
.br-diagnostics { border: 1px solid var(--ui-border); border-radius: var(--ui-radius-sm); }
.br-diagnostics summary { padding: 10px 12px; cursor: pointer; color: var(--ui-text-2); }
.br-diagnostics ul { margin: 0; padding: 0 16px 12px 30px; color: var(--ui-text-2); }
.br-diagnostics li + li { margin-top: 5px; }
.br-error { margin: 0; color: var(--ui-danger); }
.br-receipt { margin: 0; }
.br-actions { display: flex; justify-content: flex-end; gap: 8px; flex-wrap: wrap; }
.br-actions button {
  padding: 8px 14px;
  border: 1px solid var(--ui-border);
  border-radius: var(--ui-radius-sm);
  font: inherit;
  font-weight: 600;
  color: var(--ui-text-2);
  background: var(--ui-surface-2);
  cursor: pointer;
}
.br-actions .br-primary { border-color: var(--ui-accent); color: var(--ui-accent-on); background: var(--ui-accent); }
.br-actions button:disabled { opacity: .55; cursor: not-allowed; }
</style>
