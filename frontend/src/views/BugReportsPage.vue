<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { SidePanel } from '@/components/common/SidePanel'
import { useBugReportContext } from '@/bugReports/useBugReportContext'
import type { BugReportDetail, BugReportDiagnostics, BugReportSummary } from '@/bugReports/types'
import { t } from '@/i18n'
import { dateLocale, fmtDateTime } from '@/i18n/date'
import { useRbacStore } from '@/store'
import { bugReportError, bugReportSupport } from '@/store/data/bugReports'

const PAGE_SIZE = 25
const numberFormat = computed(() => new Intl.NumberFormat(dateLocale()))
const rbac = useRbacStore()
const currentContext = useBugReportContext()
const canRead = computed(() => Boolean(currentContext()) && rbac.permsLoaded && rbac.can('bug_reports', 'view'))
const items = shallowRef<BugReportSummary[]>([])
const report = shallowRef<BugReportDetail>()
const total = ref(0)
const offset = ref(0)
const number = ref('')
const query = ref('')
const queryInvalid = ref(false)
const listBusy = ref(false)
const detailBusy = ref(false)
const listError = ref('')
const detailError = ref('')
let listRequest: AbortController | undefined
let detailRequest: AbortController | undefined

function author(item: BugReportSummary) {
  if (item.anonymous) return t('bugReports.anonymousAuthor')
  return item.author_name || (item.author_id ? `#${item.author_id}` : t('bugReports.deletedAuthor'))
}

const TECHNICAL_FIELDS = [
  'frontend_version', 'backend_version', 'os', 'browser', 'runtime_version', 'architecture', 'memory_mib',
] as const satisfies readonly (keyof BugReportDiagnostics)[]

function readFailure(error: unknown, detail = false): string {
  const { status } = bugReportError(error)
  if (status === 401) return 'bugReports.sessionChanged'
  if (status === 403) return 'bugReports.forbidden'
  if (status === 404) return detail ? 'bugReports.notFound' : 'bugReports.unavailable'
  return 'bugReports.readError'
}

function closeDetail() {
  detailRequest?.abort()
  detailRequest = undefined
  number.value = ''
  report.value = undefined
  detailError.value = ''
  detailBusy.value = false
}

async function loadList(nextOffset: number) {
  const context = currentContext()
  if (!context || !canRead.value) return
  listRequest?.abort()
  const request = new AbortController()
  listRequest = request
  const isCurrent = () => listRequest === request && canRead.value && currentContext() === context
  listBusy.value = true
  listError.value = ''
  try {
    const page = await bugReportSupport.list(PAGE_SIZE, nextOffset, request.signal)
    if (!isCurrent()) return
    items.value = page.items
    total.value = page.total
    offset.value = nextOffset
  } catch (error) {
    if (!isCurrent()) return
    listError.value = readFailure(error)
    if ([401, 403].includes(bugReportError(error).status ?? 0)) {
      items.value = []
      total.value = 0
      closeDetail()
    }
  } finally {
    if (isCurrent()) listBusy.value = false
  }
}

async function openReport(id: number, label: string) {
  const context = currentContext()
  if (!context || !canRead.value) return
  closeDetail()
  const request = new AbortController()
  detailRequest = request
  const isCurrent = () => detailRequest === request && canRead.value && currentContext() === context
  number.value = label
  detailBusy.value = true
  try {
    const item = await bugReportSupport.detail(id, request.signal)
    if (isCurrent()) report.value = item
  } catch (error) {
    if (!isCurrent()) return
    detailError.value = readFailure(error, true)
    if ([401, 403].includes(bugReportError(error).status ?? 0)) {
      listRequest?.abort()
      listRequest = undefined
      items.value = []
      total.value = 0
      listBusy.value = false
      listError.value = detailError.value
    }
  } finally {
    if (isCurrent()) detailBusy.value = false
  }
}

function lookup() {
  const match = /^CW-([1-9]\d*)$/i.exec(query.value.trim())
  const id = Number(match?.[1])
  queryInvalid.value = !Number.isSafeInteger(id)
  if (!queryInvalid.value) void openReport(id, `CW-${id}`)
}

function clear() {
  listRequest?.abort()
  listRequest = undefined
  closeDetail()
  items.value = []
  total.value = 0
  offset.value = 0
  query.value = ''
  queryInvalid.value = false
  listError.value = ''
  listBusy.value = false
}

watch([currentContext, canRead], ([context, allowed]) => {
  clear()
  if (context && allowed) void loadList(0)
}, { immediate: true })
onBeforeUnmount(clear)
</script>

<template>
  <section class="br-page">
    <h1>{{ t('bugReports.supportTitle') }}</h1>
    <template v-if="canRead">
      <form class="br-search" role="search" @submit.prevent="lookup">
        <label>
          {{ t('bugReports.number') }}
          <input v-model="query" placeholder="CW-1042" maxlength="24"
            :aria-invalid="queryInvalid" @input="queryInvalid = false" />
        </label>
        <button type="submit" class="br-button" :disabled="!query.trim()">{{ t('bugReports.find') }}</button>
      </form>
      <p v-if="queryInvalid" class="br-error" role="alert">{{ t('bugReports.numberFormat') }}</p>

      <p v-if="listBusy" role="status">{{ t('bugReports.loading') }}</p>
      <div v-if="listError" class="br-error-line">
        <p class="br-error" role="alert">{{ t(listError) }}</p>
        <button class="br-button" type="button" :disabled="listBusy" @click="loadList(offset)">{{ t('bugReports.retryLoad') }}</button>
      </div>
      <p v-else-if="!items.length && !listBusy">{{ t('bugReports.empty') }}</p>
      <template v-if="items.length">
        <ul class="br-list">
          <li v-for="item in items" :key="item.id">
            <button type="button" class="br-row" @click="openReport(item.id, item.number)">
              <strong>{{ item.number }}</strong>
              <span class="br-description">{{ item.description }}</span>
              <span class="br-meta">{{ author(item) }} · {{ fmtDateTime(item.created_at) }}</span>
            </button>
          </li>
        </ul>
        <div v-if="total > PAGE_SIZE" class="br-pagination">
          <button type="button" class="br-button" :disabled="!offset || listBusy"
            @click="loadList(Math.max(0, offset - PAGE_SIZE))">{{ t('bugReports.previous') }}</button>
          <span>{{ t('bugReports.pageRange', { first: numberFormat.format(offset + 1), last: numberFormat.format(offset + items.length), total: numberFormat.format(total) }) }}</span>
          <button type="button" class="br-button" :disabled="offset + items.length >= total || listBusy"
            @click="loadList(offset + PAGE_SIZE)">{{ t('bugReports.next') }}</button>
        </div>
      </template>
    </template>
    <p v-else-if="rbac.permsLoaded" class="br-error" role="alert">{{ t('bugReports.forbidden') }}</p>
    <p v-else-if="!rbac.permissionsError" role="status">{{ t('bugReports.loading') }}</p>

    <SidePanel :open="canRead && Boolean(number)" :title="number" @close="closeDetail">
      <p v-if="detailBusy" role="status">{{ t('bugReports.loading') }}</p>
      <p v-else-if="detailError" class="br-error" role="alert">{{ t(detailError) }}</p>
      <article v-else-if="report" class="br-card">
        <p class="br-meta">{{ author(report) }} · {{ fmtDateTime(report.created_at) }}</p>
        <section>
          <h2>{{ t('bugReports.description') }}</h2>
          <p class="br-report-text">{{ report.description }}</p>
        </section>
        <section>
          <h2>{{ t('bugReports.steps') }}</h2>
          <p class="br-report-text">{{ report.steps }}</p>
        </section>
        <section>
          <h2>{{ t('bugReports.environment') }}</h2>
          <dl class="br-environment">
            <dt>{{ t('bugReports.fields.platform') }}</dt>
            <dd>{{ t(`bugReports.platform.${report.diagnostics.platform}`) }}</dd>
            <template v-for="field in TECHNICAL_FIELDS" :key="field">
              <template v-if="report.diagnostics[field] != null">
                <dt>{{ t(`bugReports.fields.${field}`) }}</dt>
                <dd>{{ field === 'memory_mib' ? numberFormat.format(report.diagnostics[field]) : report.diagnostics[field] }}</dd>
              </template>
            </template>
            <template v-if="report.diagnostics.viewport_width && report.diagnostics.viewport_height">
              <dt>{{ t('bugReports.fields.viewport') }}</dt>
              <dd>{{ numberFormat.format(report.diagnostics.viewport_width) }} × {{ numberFormat.format(report.diagnostics.viewport_height) }}</dd>
            </template>
          </dl>
        </section>
        <section>
          <h2>{{ t('bugReports.events') }}</h2>
          <p v-if="!report.diagnostics.events.length">{{ t('bugReports.noEvents') }}</p>
          <ol v-else class="br-events">
            <li v-for="(event, index) in report.diagnostics.events" :key="index">
              <span class="br-meta">{{ fmtDateTime(event.at) }}</span>
              <span>{{ t(`bugReports.kind.${event.kind}`) }} · <code>{{ event.code }}</code></span>
              <code v-if="event.route">{{ event.route }}</code>
              <span v-if="event.status">HTTP {{ event.status }}</span>
              <span v-if="event.count && event.count > 1">× {{ numberFormat.format(event.count) }}</span>
              <span v-if="event.request_id" class="br-request-id">{{ t('bugReports.requestId') }} <code>{{ event.request_id }}</code></span>
            </li>
          </ol>
        </section>
      </article>
    </SidePanel>
  </section>
</template>

<style scoped>
.br-page { display: grid; gap: 16px; max-width: 1000px; color: var(--ui-text); }
.br-page h1, .br-page p, .br-card p { margin: 0; }
.br-search, .br-search label, .br-pagination, .br-error-line { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.br-search input, .br-button {
  padding: 8px 12px;
  color: var(--ui-text);
  background: var(--ui-surface);
  border: 1px solid var(--ui-border-strong);
  border-radius: var(--ui-radius-sm);
  font: inherit;
}
.br-search input { width: 10em; }
.br-button { cursor: pointer; }
.br-button:disabled { opacity: .55; cursor: not-allowed; }
.br-list, .br-events { list-style: none; padding: 0; margin: 0; }
.br-list { border: 1px solid var(--ui-border); border-radius: var(--ui-radius-sm); overflow: hidden; }
.br-list li + li { border-top: 1px solid var(--ui-border); }
.br-row {
  display: grid;
  grid-template-columns: minmax(7em, auto) 1fr minmax(10em, auto);
  text-align: start;
  align-items: baseline;
  gap: 12px;
  width: 100%;
  padding: 12px;
  border: 0;
  background: var(--ui-surface);
  color: var(--ui-text);
  font: inherit;
  cursor: pointer;
}
.br-row:hover { background: var(--ui-surface-2); }
.br-row:focus-visible { outline: 2px solid var(--ui-accent); outline-offset: -2px; }
.br-row strong { color: var(--ui-accent); }
.br-description, .br-meta, .br-card { overflow-wrap: anywhere; }
.br-error { color: var(--ui-danger); }
.br-meta { color: var(--ui-text-muted); font-size: calc(13px * var(--ui-font-scale, 1)); }
.br-card { display: grid; gap: 20px; }
.br-card h2 { margin: 0 0 6px; font-size: calc(16px * var(--ui-font-scale, 1)); }
.br-report-text { white-space: pre-wrap; }
.br-environment { display: grid; grid-template-columns: minmax(8em, auto) 1fr; gap: 5px 12px; margin: 0; }
.br-environment dt { color: var(--ui-text-muted); }
.br-environment dd { margin: 0; }
.br-events li { display: flex; gap: 5px 10px; flex-wrap: wrap; border-top: 1px solid var(--ui-border); padding: 8px 0; }
.br-request-id { flex-basis: 100%; }
@media (max-width: 640px) {
  .br-row { grid-template-columns: 1fr; gap: 4px; }
}
</style>
