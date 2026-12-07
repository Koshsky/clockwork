import axios from 'axios'
import { ApplicationApi, BugReportsApi, Configuration } from '@/api'
import { API_PREFIX, getApiUrl } from '@/config'
import { currentLocale } from '@/i18n'
import { httpConfiguration } from './httpConfiguration'
import type { BugReportDetail, BugReportPage, BugReportReceipt, BugReportRequest, BugReportSummary } from '@/bugReports/types'

// The fetch adapter maps withCredentials=false to credentials:'omit', even for
// same-origin requests. A separate instance also keeps public requests out of auth retry.
const anonymousTransport = axios.create({
  adapter: 'fetch', withCredentials: false, withXSRFToken: false, timeout: 10000,
  fetchOptions: { redirect: 'error' }, headers: { Authorization: false, Cookie: false },
})

function publicReportConfiguration(): Configuration {
  const api = new URL(getApiUrl() ?? API_PREFIX, window.location.origin)
  if (api.origin !== window.location.origin || api.username || api.password || api.search || api.hash) {
    throw Object.assign(new Error('BUG_REPORT_UNAVAILABLE'), { code: 'BUG_REPORT_UNAVAILABLE', status: 404 })
  }
  return new Configuration({ basePath: api.origin + api.pathname })
}

export async function readBugReportBackendVersion(signal: AbortSignal): Promise<string | undefined> {
  const client = new ApplicationApi(publicReportConfiguration(), undefined, anonymousTransport)
  const { data } = await client.aboutGet({ signal, timeout: 2000, headers: { 'Accept-Language': currentLocale() } })
  return data.data?.version
}

function receipt(data: { id?: number; number?: string } | undefined): BugReportReceipt {
  if (!data?.id || !Number.isSafeInteger(data.id) || data.id < 1 || data.number !== `CW-${data.id}`) {
    throw new Error('BUG_REPORT_RECEIPT_MISSING')
  }
  return { id: data.id, number: data.number }
}

function summary(data: Partial<BugReportSummary>): BugReportSummary {
  if (data.created_at == null || data.description == null) throw new Error('BUG_REPORT_SUMMARY_MISSING')
  return { ...receipt(data), author_id: data.author_id, author_name: data.author_name, anonymous: data.anonymous,
    created_at: data.created_at, description: data.description }
}

export async function postBugReport(request: BugReportRequest, signal: AbortSignal, expectedSessionEpoch: string) {
  const options = { signal, expectedSessionEpoch, silentError: true }
  const response = await new BugReportsApi(httpConfiguration()).createBugReport(request, options)
  if (response.status !== 200 && response.status !== 201) throw new Error('BUG_REPORT_STATUS_UNEXPECTED')
  return receipt(response.data.data)
}

export async function postAnonymousBugReport(request: BugReportRequest, signal: AbortSignal) {
  const client = new BugReportsApi(publicReportConfiguration(), undefined, anonymousTransport)
  const response = await client.createAnonymousBugReport(request, {
    signal, headers: { 'Accept-Language': currentLocale() },
  })
  if (response.status !== 200 && response.status !== 201) throw new Error('BUG_REPORT_STATUS_UNEXPECTED')
  return receipt(response.data.data)
}

export async function readBugReports(limit: number, offset: number, signal: AbortSignal, expectedSessionEpoch: string): Promise<BugReportPage> {
  const options = { signal, expectedSessionEpoch }
  const { data } = (await new BugReportsApi(httpConfiguration()).listBugReports(limit, offset, options)).data
  if (data?.total == null || !Array.isArray(data.items)) throw new Error('BUG_REPORT_LIST_MISSING')
  return { total: data.total, items: data.items.map(summary) }
}

export async function readBugReport(id: number, signal: AbortSignal, expectedSessionEpoch: string): Promise<BugReportDetail> {
  const options = { signal, expectedSessionEpoch }
  const { data } = (await new BugReportsApi(httpConfiguration()).getBugReport(id, options)).data
  if (!data || data.steps == null || !data.diagnostics) throw new Error('BUG_REPORT_DETAIL_MISSING')
  const info = data.diagnostics
  if (info.schema !== 1 || (info.platform !== 'web' && info.platform !== 'desktop')) throw new Error('BUG_REPORT_DIAGNOSTICS_MISSING')
  return {
    ...summary(data),
    steps: data.steps,
    diagnostics: {
      ...info, schema: info.schema, platform: info.platform,
      events: (info.events ?? []).flatMap(event => {
        if (event.at == null || event.code == null ||
          (event.kind !== 'error' && event.kind !== 'navigation' && event.kind !== 'action')) return []
        return [{ ...event, at: event.at, code: event.code, kind: event.kind }]
      }),
    },
  }
}
