'use strict'
const { test } = require('node:test')
const assert = require('node:assert/strict')
const { EventEmitter } = require('node:events')
const fs = require('node:fs/promises')
const path = require('node:path'), os = require('node:os')
const { createDiagnostics } = require('../desktop/diagnostics.cjs')
const { createDiagnosticsIpc, CHANNEL } = require('../desktop/diagnostics-ipc.cjs')
const { randomUUID } = require('node:crypto')
const { createBugReportsIpc, CHANNEL: BUG_REPORT_CHANNEL } = require('../desktop/bug-reports.cjs')
const { startDesktop } = require('../desktop/application.cjs')
const { CHANNEL: SESSION_CHANNEL } = require('../desktop/session-ipc.cjs')

async function fixture(t) {
  const directory = await fs.mkdtemp(path.join(os.tmpdir(), 'cw-diag-ipc-'))
  const journal = createDiagnostics({ directory, version: '2.2.0' })
  const state = { contextId: 'own', server: 'https://private.invalid/api/v1', mode: 'offline', user: { id: 7, name: 'private-person' } }
  journal.setContext(state)
  const handlers = new Map(), listeners = new Set()
  const window = { document: 0, contents: { id: 1, isDestroyed: () => false } }
  const file = path.join(directory, 'report.json')
  const session = { status: () => structuredClone(state), subscribe(fn) { listeners.add(fn); return () => listeners.delete(fn) } }
  let chooser = async () => ({ filePath: file, canceled: false }), calls = 0
  const service = { status: () => ({ storage: { phase: 'ready', path: 'private-path' }, sync: { reachable: false, lastPullAt: 1, user: 'private-person' } }) }
  const storage = { forScope(scope) { assert.equal(scope.accountId, 7); return { queueStats: async () => ({ total: 3, pending: 2, ready: 1, blocked: 1, retry_waiting: 0, unknown: 1, conflict: 1, rejected: 0, retries: 1, oldest_created_at: 1, raw: 'private-person' }) } } }
  const bridge = createDiagnosticsIpc({ ipcMain: { handle(key, fn) { handlers.set(key, fn) }, removeHandler(key) { handlers.delete(key) } },
    trusted: event => event === 'trusted' ? window : null, session, service, storage, journal, version: '2.2.0',
    showSaveDialog: (...args) => { calls++; return chooser(...args) } })
  const invoke = request => handlers.get(CHANNEL)('trusted', { contextId: state.contextId, ...request })
  t.after(async () => { bridge.dispose(); await journal.close(); await fs.rm(directory, { recursive: true, force: true }) })
  return { journal, storage, state, window, file, invoke, handlers, setChooser: fn => { chooser = fn }, calls: () => calls, change() { state.contextId = 'other'; journal.setContext(state); for (const listener of listeners) listener() } }
}

test('preview contains only safe current aggregates; saved bytes exactly match what was previewed', async t => {
  const f = await fixture(t)
  f.journal.record('main', 'http-network', new Error('private-person'), {}, 'failed')
  const preview = await f.invoke({ action: 'preview' })
  assert.equal(preview.ok, true); assert.equal(f.calls(), 0)
  assert.equal(preview.value.report.state.queue.blocked, 1)
  assert(!JSON.stringify(preview.value.report).includes('private'))
  f.journal.record('main', 'diagnostic', null, {}, 'ready')
  const result = await f.invoke({ action: 'save', snapshotId: preview.value.snapshotId })
  assert.equal(result.value.saved, true)
  assert.deepEqual(JSON.parse(await fs.readFile(f.file, 'utf8')), preview.value.report)
  if (process.platform !== 'win32') assert.equal((await fs.stat(f.file)).mode & 0o777, 0o600)
})

test('foreign context/sender, arbitrary paths and oversized reports cannot trigger a save', async t => {
  const f = await fixture(t)
  assert.equal((await f.handlers.get(CHANNEL)('foreign', { action: 'preview' })).ok, false)
  assert.equal((await f.invoke({ action: 'preview', contextId: 'other' })).ok, false)
  assert.equal((await f.invoke({ action: 'save', filePath: f.file, snapshotId: 'anything' })).ok, false)
  assert.equal((await f.invoke({ action: 'record', kind: 'pdf', diagnostic: { message: 'x'.repeat(5000) } })).ok, false)
  assert.equal(f.calls(), 0)
})

test('native cancel and account change while choosing a file never write or mix reports', async t => {
  const f = await fixture(t)
  const preview = await f.invoke({ action: 'preview' })
  f.setChooser(async () => ({ canceled: true }))
  assert.equal((await f.invoke({ action: 'save', snapshotId: preview.value.snapshotId })).value.saved, false)
  f.setChooser(async () => { f.change(); return { canceled: false, filePath: f.file } })
  assert.equal((await f.invoke({ action: 'save', snapshotId: preview.value.snapshotId, contextId: 'own' })).ok, false)
  await assert.rejects(fs.stat(f.file), { code: 'ENOENT' })
})

test('save failure never overwrites an existing file or changes the journal', async t => {
  const f = await fixture(t)
  await fs.writeFile(f.file, 'existing-user-file')
  const preview = await f.invoke({ action: 'preview' })
  assert.equal((await f.invoke({ action: 'save', snapshotId: preview.value.snapshotId })).ok, false)
  assert.equal(await fs.readFile(f.file, 'utf8'), 'existing-user-file')
  assert.equal((await f.journal.report()).records.length, preview.value.report.records.length)
})

test('renderer records are reprojected, rate bounded and detached from a previous document', async t => {
  const f = await fixture(t)
  for (let n = 0; n < 10; n++) await f.invoke({ action: 'record', kind: 'pdf', diagnostic: { event: 'diagnostic', error_code: 'private-person', stack: 'private-person' } })
  const preview = await f.invoke({ action: 'preview' })
  assert.equal(preview.value.report.records.length, 8)
  assert(!JSON.stringify(preview.value.report).includes('private-person'))
  f.window.document++
  assert.equal((await f.invoke({ action: 'save', snapshotId: preview.value.snapshotId })).ok, false)
  assert.equal(f.calls(), 0)
})

test('an unavailable business worker still permits a private report with unknown queue aggregates', async t => {
  const f = await fixture(t)
  f.storage.forScope = () => ({ queueStats: async () => { throw Object.assign(Error('private database path'), { code: 'STORAGE_UNAVAILABLE' }) } })
  const preview = await f.invoke({ action: 'preview' })
  assert.equal(preview.ok, true); assert.equal(preview.value.report.state.queue, null)
  assert(!JSON.stringify(preview.value.report).includes('private database path'))
  assert.equal(preview.value.report.records.at(-1).diagnostic.error_code, 'STORAGE_UNAVAILABLE')
})

test('desktop startup shares the diagnostics journal with authenticated bug report IPC', async t => {
  const directory = await fs.mkdtemp(path.join(os.tmpdir(), 'cw-bug-report-desktop-'))
  const exit = Promise.withResolvers()
  const app = Object.assign(new EventEmitter(), {
    isPackaged: true, getVersion: () => '2.2.0', getLocale: () => 'en', getPath: () => directory,
    requestSingleInstanceLock: () => true, whenReady: async () => {}, quit: exit.resolve,
  })
  const contents = Object.assign(new EventEmitter(), {
    id: 1, isDestroyed: () => false, send() {}, setWindowOpenHandler() {},
  })
  class BrowserWindow extends EventEmitter {
    webContents = contents
    async loadURL(url) { contents.mainFrame = { url } }
  }
  const handlers = new Map()
  const ipcMain = { handle: (name, fn) => handlers.set(name, fn), removeHandler: name => handlers.delete(name) }
  const safeStorage = { isEncryptionAvailable: () => false }
  const claims = Buffer.from(JSON.stringify({ exp: Math.floor(Date.now() / 1000) + 3600 })).toString('base64url')
  const net = { fetch: async url => Response.json(url.endsWith('/auth/login') ? {
    data: { user: { id: 7, username: 'operator' }, access_token: `e30.${claims}.signature`, refresh_token: 'fixture-refresh' },
  } : {}) }
  let startupError
  const dialog = { showErrorBox: (_, detail) => { startupError = detail } }
  const { ready } = startDesktop({ app, BrowserWindow, ipcMain, dialog, safeStorage, net }, { webDir: directory, basePort: 0 })
  t.after(async () => {
    if (await ready) {
      app.emit('before-quit', { preventDefault() {} })
      await exit.promise
    }
    await fs.rm(directory, { recursive: true, force: true })
  })
  assert.ok(await ready, startupError)
  const event = { sender: contents, senderFrame: contents.mainFrame }
  const invoke = (channel, request) => handlers.get(channel)(event, request)
  const selected = await invoke(SESSION_CHANNEL, { action: 'selectServer', server: 'https://erp.example' })
  assert.equal(selected.ok, true)
  const login = await invoke(SESSION_CHANNEL, { action: 'login', username: 'operator', password: 'fixture-password', server: selected.value.server })
  assert.equal(login.ok, true)
  assert.equal(login.value.mode, 'online')
  const { contextId } = login.value
  const requestId = 'ab'.repeat(16)
  const record = await invoke(CHANNEL, { action: 'record', contextId, kind: 'api', diagnostic: { event: 'diagnostic', error_code: 'ERR_NETWORK', request_id: requestId } })
  assert.deepEqual(record, { ok: true })
  const preview = await invoke(BUG_REPORT_CHANNEL, { action: 'prepare', contextId, events: [] })
  assert.equal(preview.ok, true)
  assert.equal(preview.value.diagnostics.frontend_version, '2.2.0')
  assert.ok(preview.value.diagnostics.events.some(row => row.code === 'ERR_NETWORK' && row.request_id === requestId))
})

async function bugReportFixture(t) {
  const directory = await fs.mkdtemp(path.join(os.tmpdir(), 'cw-bug-report-'))
  let time = Date.now()
  const now = () => time
  const journal = createDiagnostics({ directory, version: '2.2.0', now })
  const state = { contextId: 'original', mode: 'online', server: 'https://private.invalid/api/v1', user: { id: 7, name: 'private-person' } }
  journal.setContext(state)
  const windows = new Map([1, 2].map(id => [id, { document: 0, contents: { id, isDestroyed: () => false } }]))
  const handlers = new Map(), listeners = new Set(), calls = []
  let reply = async () => ({ status: 201, data: { data: { id: 3, number: 'CW-3' } } })
  const session = {
    status: () => structuredClone(state),
    subscribe(fn) { listeners.add(fn); return () => listeners.delete(fn) },
    api(owner, request, options) { calls.push({ owner, request, options }); return reply(options) },
    sendAnonymousReport(owner, request, isCurrent) { calls.push({ owner, request, isCurrent }); return reply() },
  }
  const ipc = createBugReportsIpc({
    ipcMain: { handle(key, fn) { handlers.set(key, fn) }, removeHandler(key) { handlers.delete(key) } },
    trusted: event => windows.get(event), session, journal, version: '2.2.0', now,
  })
  const invoke = (request, window = 1) => handlers.get(BUG_REPORT_CHANNEL)(window, { contextId: state.contextId, ...request })
  t.after(async () => { ipc.dispose(); await journal.close(); await fs.rm(directory, { recursive: true, force: true }) })
  return {
    calls, invoke, journal, now, state,
    setReply(fn) { reply = fn },
    advance(milliseconds) { time += milliseconds },
    advanceDocument(window = 1) { windows.get(window).document++ },
    navigate(window = 1) { ipc.detach(window); windows.get(window).document++ },
    setMode(mode) {
      state.mode = mode
      for (const listener of listeners) listener(state)
    },
    switchAccount() {
      state.user = { id: 8, name: 'next-account' }; state.contextId = 'other'
      journal.setContext(state)
      for (const listener of listeners) listener(state)
    },
  }
}

test('bug report freezes a bounded safe snapshot and retries a lost reply using the same body', async t => {
  const f = await bugReportFixture(t)
  f.journal.record('main', 'http-network', new Error('aged event'), {}, 'failed')
  f.advance(16 * 60 * 1000)
  const requestId = 'ab'.repeat(16)
  f.journal.rememberBackendVersion('2.3.0', f.journal.contextToken())
  f.journal.record('main', 'http-network', { code: 'ERR_NETWORK', message: 'private failure' }, { request_id: requestId }, 'failed')
  const preview = await f.invoke({
    action: 'prepare', viewportWidth: 1440, viewportHeight: 70000,
    events: [
      { at: f.now(), kind: 'navigation', code: 'opened', route: 'planner', request_id: 'renderer supplied ID' },
      { at: f.now(), kind: 'navigation', code: 'opened', route: 'private/project/path' },
      { at: f.now() + 1, kind: 'navigation', code: 'opened', route: 'projects' },
      { at: f.now(), kind: 'error', code: 'private error', route: 'planner' },
    ],
  })
  assert.equal(preview.ok, true)
  assert.deepEqual(preview.value.diagnostics.events, [
    { at: f.now(), kind: 'error', code: 'ERR_NETWORK', request_id: requestId },
    { at: f.now(), kind: 'navigation', code: 'opened', route: 'planner' },
  ])
  assert.equal(preview.value.diagnostics.frontend_version, '2.2.0')
  assert.equal(preview.value.diagnostics.backend_version, '2.3.0')
  assert.equal(preview.value.diagnostics.viewport_width, 1440)
  assert.equal(preview.value.diagnostics.viewport_height, undefined)
  const submit = { action: 'submit', snapshotId: preview.value.snapshotId, clientReportId: randomUUID(), description: ' Broken view ', steps: ' Open planner ' }
  f.setReply(async () => { throw Error('private data in transport error') })
  assert.deepEqual(await f.invoke(submit), { ok: false, error: 'BUG_REPORT_SEND_UNCONFIRMED' })
  f.journal.record('main', 'diagnostic', null, {}, 'observed')
  assert.deepEqual(await f.invoke({ ...submit, description: 'Edited' }), { ok: false, error: 'BUG_REPORT_CONFLICT', status: 409 })
  f.setReply(async () => ({ status: 200, data: { data: { id: 3, number: 'CW-3' } } }))
  assert.deepEqual(await f.invoke(submit), { ok: true, value: { id: 3, number: 'CW-3' } })
  assert.equal(f.calls.length, 2)
  const [first, retry] = f.calls
  assert.equal(first.owner, '1:0')
  assert.equal(first.request.operation, 'POST /bug-reports')
  assert.equal(first.options.bypassQueue, true)
  assert.equal(first.options.abortOnDetach, true)
  assert.deepEqual(first.request.body, {
    client_report_id: submit.clientReportId, description: 'Broken view', steps: 'Open planner', diagnostics: preview.value.diagnostics,
  })
  assert.deepEqual(retry.request.body, first.request.body)
  assert(!JSON.stringify(retry.request.body).includes('private'))
})

test('bug report rejects untrusted, oversized, foreign and stale requests without dispatch', async t => {
  const f = await bugReportFixture(t)
  const prepare = { action: 'prepare', events: [] }
  assert.equal((await f.invoke(prepare, 3)).error, 'BUG_REPORT_UNTRUSTED')
  assert.equal((await f.invoke({ ...prepare, events: [{ code: 'ф'.repeat(34 * 1024) }] })).error, 'BUG_REPORT_INVALID')
  assert.equal((await f.invoke({ ...prepare, events: Array.from({ length: 51 }, () => ({})) })).error, 'BUG_REPORT_INVALID')
  const preview = await f.invoke(prepare)
  const submit = { action: 'submit', snapshotId: preview.value.snapshotId, clientReportId: randomUUID(), description: 'Broken view', steps: 'Open planner' }
  assert.equal((await f.invoke(submit, 2)).error, 'BUG_REPORT_CONTEXT_CHANGED')
  assert.equal((await f.invoke({ ...submit, server: 'https://other.invalid' })).error, 'BUG_REPORT_INVALID')
  assert.equal((await f.invoke({ ...submit, diagnostics: { events: [] } })).error, 'BUG_REPORT_INVALID')
  f.state.mode = 'offline'
  assert.equal((await f.invoke(submit)).error, 'BUG_REPORT_OFFLINE')
  f.state.mode = 'online'
  f.navigate()
  assert.equal((await f.invoke(submit)).error, 'BUG_REPORT_CONTEXT_CHANGED')
  assert.equal(f.calls.length, 0)
})

for (const anonymous of [false, true]) {
  test(`${anonymous ? 'anonymous' : 'authenticated'} report rejects a snapshot from an earlier document without detach`, async t => {
    const f = await bugReportFixture(t)
    if (anonymous) f.setMode('signedOut')
    const preview = await f.invoke({ action: anonymous ? 'prepareAnonymous' : 'prepare', events: [] })
    assert.equal(preview.ok, true)
    const request = {
      action: anonymous ? 'submitAnonymous' : 'submit', snapshotId: preview.value.snapshotId, clientReportId: randomUUID(),
      description: 'Broken view', steps: 'Open the page',
    }
    f.advanceDocument()
    assert.deepEqual(await f.invoke(request), { ok: false, error: 'BUG_REPORT_CONTEXT_CHANGED' })
    assert.equal(f.calls.length, 0)
  })
}

test('bug report reports an absent API explicitly to the renderer', async t => {
  const f = await bugReportFixture(t)
  const preview = await f.invoke({ action: 'prepare', events: [] })
  f.setReply(async () => ({ status: 404, data: null }))
  const reply = await f.invoke({
    action: 'submit', snapshotId: preview.value.snapshotId, clientReportId: randomUUID(),
    description: 'Broken view', steps: 'Open planner',
  })
  assert.deepEqual(reply, { ok: false, error: 'BUG_REPORT_UNAVAILABLE', status: 404 })
})

test('anonymous desktop report keeps only public navigation and device fields and freezes retries', async t => {
  const f = await bugReportFixture(t)
  const events = [
    { at: f.now(), kind: 'navigation', code: 'opened', route: 'login', request_id: 'ab'.repeat(16), status: 401 },
    { at: f.now(), kind: 'navigation', code: 'opened', route: 'planner' },
    { at: f.now(), kind: 'error', code: 'ERR_NETWORK', route: 'login' },
  ]
  const prepare = { action: 'prepareAnonymous', events }
  assert.equal((await f.invoke(prepare)).error, 'BUG_REPORT_CONTEXT_CHANGED')
  f.state.mode = 'signedOut'
  f.journal.recentSnapshot = () => { throw Error('Guest diagnostics must not read the journal') }
  const preview = await f.invoke(prepare)
  assert.equal(preview.ok, true)
  assert.equal(preview.value.diagnostics.frontend_version, '2.2.0')
  assert.equal(preview.value.diagnostics.backend_version, undefined)
  assert.deepEqual(preview.value.diagnostics.events, [{ at: f.now(), kind: 'navigation', code: 'opened', route: 'login' }])

  const submit = {
    action: 'submitAnonymous', snapshotId: preview.value.snapshotId, clientReportId: randomUUID(),
    description: 'Login failed', steps: 'Open the login page',
  }
  assert.equal((await f.invoke(submit, 2)).error, 'BUG_REPORT_CONTEXT_CHANGED')
  assert.equal((await f.invoke({ ...submit, server: 'https://other.invalid' })).error, 'BUG_REPORT_INVALID')
  const selected = f.state.server
  f.state.server = 'https://second.invalid/api/v1'
  assert.equal((await f.invoke(submit)).error, 'BUG_REPORT_CONTEXT_CHANGED')
  f.state.server = selected
  assert.equal(f.calls.length, 0)
  f.setReply(async () => { throw Error('simulated lost response') })
  assert.equal((await f.invoke(submit)).error, 'BUG_REPORT_SEND_UNCONFIRMED')
  f.setReply(async () => ({ status: 200, data: { data: { id: 3, number: 'CW-3' } } }))
  assert.deepEqual(await f.invoke(submit), { ok: true, value: { id: 3, number: 'CW-3' } })
  const [first, retry] = f.calls
  assert.equal(first.request.server, selected)
  assert.equal(first.request.body.client_report_id, submit.clientReportId)
  assert.deepEqual(first.request.body.diagnostics, preview.value.diagnostics)
  assert.deepEqual(retry.request, first.request)
  assert(first.isCurrent())
  f.navigate()
  assert.equal(first.isCurrent(), false)
  assert.equal((await f.invoke(submit)).error, 'BUG_REPORT_CONTEXT_CHANGED')
})

test('bug report clears proofs and recent journal when the account changes during submission', async t => {
  const f = await bugReportFixture(t)
  f.journal.record('main', 'diagnostic', { code: 'ERR_NETWORK' }, {}, 'failed')
  const prepare = { action: 'prepare', events: [] }
  const preview = await f.invoke(prepare)
  const submit = { action: 'submit', snapshotId: preview.value.snapshotId, clientReportId: randomUUID(), description: 'Broken view', steps: 'Open planner' }
  let finish
  f.setReply(() => new Promise(resolve => { finish = resolve }))
  const attempt = f.invoke(submit)
  assert.equal((await f.invoke(submit)).error, 'BUG_REPORT_BUSY')
  assert.equal((await f.invoke(prepare)).error, 'BUG_REPORT_BUSY')
  f.switchAccount()
  assert.equal(f.calls[0].options.isCurrent(), false)
  finish({ status: 201, data: { data: { id: 3, number: 'CW-3' } } })
  assert.equal((await attempt).error, 'BUG_REPORT_CONTEXT_CHANGED')
  assert.equal((await f.invoke(submit)).error, 'BUG_REPORT_CONTEXT_CHANGED')
  assert.deepEqual((await f.invoke(prepare)).value.diagnostics.events, [])
})

test('an offline transition cancels a paused authenticated report even after reconnect', async t => {
  const f = await bugReportFixture(t)
  const preview = await f.invoke({ action: 'prepare', events: [] })
  assert.equal(preview.ok, true)
  const request = {
    action: 'submit', snapshotId: preview.value.snapshotId, clientReportId: randomUUID(),
    description: 'Broken view', steps: 'Open the page',
  }
  const dispatch = Promise.withResolvers()
  let posts = 0
  f.setReply(async ({ isCurrent }) => {
    await dispatch.promise
    if (!isCurrent()) throw new Error('SESSION_CONTEXT_CHANGED')
    posts++
    return { status: 201, data: { data: { id: 3, number: 'CW-3' } } }
  })
  const pending = f.invoke(request)
  const { isCurrent } = f.calls[0].options
  const onlineBefore = isCurrent()
  f.setMode('offline')
  const currentWhileOffline = isCurrent()
  f.setMode('online')
  const currentAfterReconnect = isCurrent()
  dispatch.resolve()
  assert.deepEqual(await pending, { ok: false, error: 'BUG_REPORT_OFFLINE' })
  assert.equal(onlineBefore, true)
  assert.equal(currentWhileOffline, false)
  assert.equal(currentAfterReconnect, false)
  assert.equal(posts, 0)
})
