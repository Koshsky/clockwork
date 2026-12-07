'use strict'

const { randomUUID } = require('node:crypto')
const { totalmem } = require('node:os')
const { bounded } = require('./protocol.cjs')
const { diagnosticEvent } = require('./command-diagnostics.cjs')

const CHANNEL = 'erp:bug-reports'
const OPERATION = 'POST /bug-reports'
const MAX_BYTES = 64 * 1024
const MAX_EVENTS = 50
const EVENT_WINDOW_MS = 15 * 60 * 1000
const PAGE_KEYS = new Set([
  'planner', 'projects', 'processes', 'resources', 'timesheet', 'employees',
  'users', 'structure', 'auto-create', 'permissions', 'audit', 'profile',
  'system-settings', 'bug-reports',
])
const FAILED_OUTCOMES = new Set(['failed', 'conflict', 'rejected', 'unknown'])
const UUID = /^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/i
const safeReply = (error, status) => ({ ok: false, error, ...(status ? { status } : {}) })

function validRequest(request) {
  if (!bounded(request, MAX_BYTES) || !request || typeof request !== 'object' ||
      typeof request.contextId !== 'string' || request.contextId.length > 128) return false
  const prepare = request.action === 'prepare' || request.action === 'prepareAnonymous'
  const allowed = prepare
    ? ['action', 'contextId', 'events', 'viewportWidth', 'viewportHeight']
    : request.action === 'submit' || request.action === 'submitAnonymous'
      ? ['action', 'contextId', 'snapshotId', 'clientReportId', 'description', 'steps', 'locale']
      : []
  if (!allowed.length || Object.keys(request).some(key => !allowed.includes(key))) return false
  if (prepare) return Array.isArray(request.events) && request.events.length <= MAX_EVENTS
  if (typeof request.snapshotId !== 'string' || !UUID.test(request.snapshotId) ||
      typeof request.clientReportId !== 'string' || !UUID.test(request.clientReportId) ||
      typeof request.description !== 'string' || typeof request.steps !== 'string' ||
      !['en', 'ru', undefined].includes(request.locale)) return false
  const descriptionLength = [...request.description.trim()].length
  const stepsLength = [...request.steps.trim()].length
  return descriptionLength > 0 && descriptionLength <= 2000 && stepsLength > 0 && stepsLength <= 4000
}

function captureDiagnostics(snapshot, request, now, anonymous) {
  const events = []
  const recent = at => Number.isSafeInteger(at) && at > 0 && at >= now - EVENT_WINDOW_MS && at <= now
  for (const row of snapshot.records) {
    if (!recent(row.at)) continue
    // The local journal already projects every row to controlled codes.
    const diagnostic = row.diagnostic
    const failed = FAILED_OUTCOMES.has(row.outcome) || diagnostic.status >= 400
    events.push({
      at: row.at,
      kind: failed ? 'error' : 'action',
      code: failed ? diagnostic.error_code : diagnostic.event + '.' + row.outcome,
      ...(diagnostic.status != null ? { status: diagnostic.status } : {}),
      ...(diagnostic.request_id ? { request_id: diagnostic.request_id } : {}),
    })
  }
  for (const event of request.events) {
    if (!event || !recent(event.at)) continue
    if (anonymous ? event.route !== 'login' : !PAGE_KEYS.has(event.route)) continue
    const navigation = event.kind === 'navigation' && event.code === 'opened'
    const inspect = event.kind === 'action' && event.code === 'resource_usage_opened' && event.route === 'planner'
    if (navigation || inspect) events.push({ at: event.at, kind: event.kind, code: event.code, route: event.route })
  }
  const diagnostics = {
    schema: 1, platform: 'desktop',
    frontend_version: snapshot.frontend_version, backend_version: snapshot.backend_version,
    os: process.platform, architecture: process.arch, runtime_version: process.versions.electron,
    memory_mib: Math.max(256, Math.round(totalmem() / (256 * 1024 * 1024)) * 256),
    events: events.sort((left, right) => right.at - left.at).slice(0, MAX_EVENTS),
  }
  for (const [source, target] of [['viewportWidth', 'viewport_width'], ['viewportHeight', 'viewport_height']]) {
    if (Number.isSafeInteger(request[source]) && request[source] > 0 && request[source] <= 65535) diagnostics[target] = request[source]
  }
  return diagnostics
}

function createBugReportsIpc({ ipcMain, trusted, session, journal, version, now = Date.now }) {
  const prepared = new Map()
  let context = session.status().contextId
  let disposed = false, offlineGeneration = 0
  const stop = session.subscribe(state => {
    if (state.mode !== 'online') offlineGeneration++
    if (state.contextId === context) return
    context = state.contextId
    prepared.clear()
  })

  ipcMain.handle(CHANNEL, async (event, request) => {
    const window = trusted(event)
    if (!window) return safeReply('BUG_REPORT_UNTRUSTED')
    if (!validRequest(request)) return safeReply('BUG_REPORT_INVALID')
    const owner = window.contents.id, document = window.document
    const anonymous = request.action === 'prepareAnonymous' || request.action === 'submitAnonymous'
    const server = session.status().server
    const matches = () => {
      if (disposed || window.contents.isDestroyed() || document !== window.document) return false
      const current = session.status()
      return current.contextId === request.contextId && current.server === server &&
        (anonymous ? Boolean(server) && current.mode === 'signedOut' : current.user != null && current.mode !== 'signedOut')
    }
    if (!matches()) return safeReply('BUG_REPORT_CONTEXT_CHANGED')
    if (request.action === 'prepare' || request.action === 'prepareAnonymous') {
      if (prepared.get(owner)?.pending) return safeReply('BUG_REPORT_BUSY')
      try {
        const snapshotId = randomUUID()
        const snapshot = anonymous
          ? { frontend_version: diagnosticEvent('diagnostic', null, { version }).version, records: [] }
          : journal.recentSnapshot()
        const diagnostics = captureDiagnostics(snapshot, request, now(), anonymous)
        prepared.set(owner, { snapshotId, diagnostics, context: request.contextId, document, server, anonymous })
        return { ok: true, value: { snapshotId, diagnostics } }
      } catch {
        return safeReply('BUG_REPORT_UNAVAILABLE')
      }
    }

    const snapshot = prepared.get(owner)
    if (!snapshot || snapshot.snapshotId !== request.snapshotId || snapshot.context !== request.contextId ||
        snapshot.document !== document || snapshot.server !== server || snapshot.anonymous !== anonymous) return safeReply('BUG_REPORT_CONTEXT_CHANGED')
    if (snapshot.pending) return safeReply('BUG_REPORT_BUSY')
    // Renewal can restore online mode before a pending submission resumes.
    const submitGeneration = offlineGeneration
    const staysOnline = () => anonymous || (offlineGeneration === submitGeneration && session.status().mode === 'online')
    if (!staysOnline()) return safeReply('BUG_REPORT_OFFLINE')
    const isCurrent = () => matches() && staysOnline()

    const body = {
      client_report_id: request.clientReportId.toLowerCase(), description: request.description.trim(),
      steps: request.steps.trim(), diagnostics: snapshot.diagnostics,
    }
    if (!bounded(body, MAX_BYTES)) return safeReply('BUG_REPORT_INVALID')
    if (snapshot.body && (
      snapshot.body.client_report_id !== body.client_report_id ||
      snapshot.body.description !== body.description || snapshot.body.steps !== body.steps
    )) return safeReply('BUG_REPORT_CONFLICT', 409)
    snapshot.body = body
    snapshot.pending = true
    try {
      const origin = owner + ':' + document
      const parameters = { contextId: request.contextId, locale: request.locale, body }
      const result = anonymous
        ? await session.sendAnonymousReport(origin, { ...parameters, server }, matches)
        : await session.api(origin, { ...parameters, operation: OPERATION, requestId: randomUUID() },
          { bypassQueue: true, isCurrent, abortOnDetach: true })
      if (!matches()) return safeReply('BUG_REPORT_CONTEXT_CHANGED')
      if (result.status !== 200 && result.status !== 201) {
        const code = result.data?.error?.code
        return safeReply(typeof code === 'string' && /^[A-Z][A-Z0-9_]{0,63}$/.test(code) ? code : 'BUG_REPORT_UNAVAILABLE', result.status)
      }
      const { id, number } = result.data?.data || {}
      if (!Number.isSafeInteger(id) || id < 1 || number !== 'CW-' + id) return safeReply('BUG_REPORT_SEND_UNCONFIRMED')
      return { ok: true, value: { id, number } }
    } catch (error) {
      if (!matches()) return safeReply('BUG_REPORT_CONTEXT_CHANGED')
      if (!staysOnline() || error?.message === 'SESSION_OFFLINE') return safeReply('BUG_REPORT_OFFLINE')
      if (error?.message === 'SESSION_CONTEXT_CHANGED') return safeReply('BUG_REPORT_CONTEXT_CHANGED')
      if (error?.message === 'SESSION_BUSY') return safeReply('BUG_REPORT_BUSY')
      if (error?.message === 'SESSION_INVALID_REQUEST') return safeReply('BUG_REPORT_UNAVAILABLE')
      return safeReply('BUG_REPORT_SEND_UNCONFIRMED')
    } finally { snapshot.pending = false }
  })

  return {
    detach(owner) { prepared.delete(owner) },
    dispose() {
      disposed = true
      stop()
      prepared.clear()
      ipcMain.removeHandler(CHANNEL)
    },
  }
}

module.exports = { CHANNEL, createBugReportsIpc }
