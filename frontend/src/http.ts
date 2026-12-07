import { guestWebDiagnostics, reportWebApiError, webDiagnostics } from './diagnostics/web'
import { diagnosticEvent } from '@/domain/diagnostics'
import { API_PREFIX, getApiUrl } from './config'
import { beginMutation, readStamp, mayApplyRead } from './offline/mutationGuard'
import axios, { type AxiosError, type InternalAxiosRequestConfig } from 'axios'
import { offlineFailFastAdapter } from './offline/failFast'
import { desktopSession, desktopSessionAdapter } from './session/desktop'
import router from './router'
import { apiErrorMessage } from './utils'
import { currentLocale, t } from './i18n'
import { notifyError } from './notify/state'
import { prepareCacheOverlay } from './platform/legacyRead'
import { cacheGet, cacheGetByPath, cachePut, userCachePrefix } from './offline/cache'
import { scheduleReplayOutboxToCache, createMutationKey } from './offline/outbox'
import { platformCapabilities } from './platform/context'
import { backendReachability } from './platform/state'
import { isOffline } from './offline/state'
import { getAccessToken, accessTokenExpired } from './token'
import { ensureAutoSession } from './offline/sync'
import { sessionEpoch } from './sessionSync'
import { isLoggedOut } from './loggedOut'

/** Paths where 401 does not mean "token expired" — we leave them alone (loop protection) */
const AUTH_PATHS = ['/auth/login', '/auth/refresh', '/auth/logout']

interface RetryableConfig extends InternalAxiosRequestConfig {
  _retried?: boolean
  expectedSessionEpoch?: string
}

/** Per-request opt-out from the global error notification: the caller owns the
 *  error UX itself (e.g. the outbox flush, whose SyncToast is its channel). */
interface SilentConfig extends InternalAxiosRequestConfig {
  silentError?: boolean
}

/** Full request URL prefixed by the current user (`u<id>:`+url) — the single
 *  cache key (both write and read). The prefix keeps each account's scoped
 *  responses separate: the Authorization header never enters the key, so
 *  without it the responses of different users would overwrite each other. */
function cacheKey(config: InternalAxiosRequestConfig): string {
  return userCachePrefix() + axios.getUri(config)
}

function isGuestWebLogin(): boolean {
  return platformCapabilities.kind === 'web' && !getAccessToken() && router.currentRoute.value.name === 'login'
}

function isGuestDiagnosticRequest(config: InternalAxiosRequestConfig): boolean {
  try {
    const origin = globalThis.location?.origin ?? 'http://localhost'
    const api = new URL(getApiUrl() ?? API_PREFIX, origin)
    const request = new URL(axios.getUri(config), origin)
    const basePath = api.pathname.replace(/\/+$/, '')
    return api.origin === origin && request.origin === origin && (
      (config.method === 'post' && request.pathname === `${basePath}/auth/login`) ||
      (config.method === 'get' && request.pathname === `${basePath}/about`)
    )
  } catch { return false }
}

/** The single in-flight refresh for all parallel 401s */
let refreshing: Promise<boolean> | null = null

function redirectToLogin() {
  const current = router.currentRoute.value
  if (current.name !== 'login') {
    void router.push({ name: 'login', query: { redirect: current.fullPath } })
  }
}

/**
 * 401 interceptor: silently refreshes the access token via the refresh token
 * and retries the request. It runs on the shared axios instance used by all
 * generated API clients (src/api/base.ts: globalAxios).
 */
export function setupHttp() {
  const diagnosticScopes = new WeakMap<object, symbol>()
  const guestDiagnosticScopes = new WeakMap<object, symbol>()
  const epochs = new WeakMap<object, string>()
  const staleSession = (config: object) => epochs.has(config) && epochs.get(config) !== sessionEpoch()
  const cancelledSession = (config: InternalAxiosRequestConfig) => new axios.CanceledError('Session context changed', config)
  const reads = new WeakMap<object, { stamp: number | null; prefix: string; key: string }>()
  const writes = new WeakMap<object, () => void>()
  const finishWrite = (config: object | undefined) => {
    if (!config) return
    writes.get(config)?.()
    writes.delete(config)
  }
  // Never attach an EMPTY Authorization header ("Bearer ") — the backend
  // answers such requests with INVALID_TOKEN (invalid authorization format),
  // which the UI misreads as «Сессия истекла». Without a token the header is
  // simply omitted; protected endpoints then return a plain 401 that flows
  // through the normal refresh/retry path below.
  axios.interceptors.request.use((config) => {
    if (platformCapabilities.kind === 'web') {
      const epoch = sessionEpoch()
      const expected = (config as RetryableConfig).expectedSessionEpoch
      if (expected !== undefined && expected !== epoch) throw cancelledSession(config)
      epochs.set(config, epoch)
      diagnosticScopes.set(config, webDiagnostics.contextToken())
    }
    if ((config.method ?? 'get').toLowerCase() === 'get') {
      reads.set(config, { stamp: readStamp(), prefix: userCachePrefix(), key: cacheKey(config) })
    }
    if (desktopSession && (window.erpDesktop?.queue || config.adapter !== offlineFailFastAdapter)) config.adapter = desktopSessionAdapter
    if (isGuestWebLogin() && isGuestDiagnosticRequest(config)) {
      guestDiagnosticScopes.set(config, guestWebDiagnostics.contextToken())
    }
    const token = getAccessToken()
    config.headers = config.headers ?? {}
    const auth = String(config.headers['authorization'] || config.headers['Authorization'] || '')
    if (auth.startsWith('Bearer ') && !token) {
      delete config.headers['authorization']
      delete config.headers['Authorization']
    }
    // The backend localizes its messages per request (pkg/messages): send the
    // interface language so error texts arrive already translated. Resolved per
    // request, so a language switch applies to the next call.
    config.headers['Accept-Language'] = currentLocale()
    const method = (config.method ?? 'get').toLowerCase()
    if (!['get', 'head', 'options'].includes(method) && !config.url?.includes('/auth/')) {
      writes.set(config, beginMutation())
      if (!config.headers.get('Idempotency-Key')) config.headers.set('Idempotency-Key', createMutationKey())
    }
    return config
  })

  // Desktop retains durable snapshots; web reads use the scoped HTTP request cache.
  axios.interceptors.response.use(
    async (response) => {
      const { config, status } = response
      finishWrite(config)
      if (staleSession(config)) throw cancelledSession(config)
      if (platformCapabilities.kind === 'web' && !AUTH_PATHS.some(path => config.url?.includes(path))) {
        isOffline.value = false
        backendReachability.value = 'reachable'
      }
      if (platformCapabilities.kind === 'web' && config.url?.split('?')[0]?.endsWith('/about')) {
        try {
          const version = response.data?.data?.version
          webDiagnostics.rememberBackendVersion(version, diagnosticScopes.get(config))
          const guestScope = guestDiagnosticScopes.get(config)
          if (guestScope && isGuestWebLogin()) guestWebDiagnostics.rememberBackendVersion(version, guestScope)
        } catch { /* Optional metadata cannot fail a read. */ }
      }
      const read = reads.get(config)
      if (
        platformCapabilities.kind !== 'web' &&
        status >= 200 &&
        status < 300 &&
        config.method === 'get' &&
        config.url &&
        !AUTH_PATHS.some((path) => config.url!.includes(path)) &&
        !config.headers.get('X-View-User-ID') &&
        read != null && read.prefix === userCachePrefix() && mayApplyRead(read.stamp)
      ) {
        // A delayed reply must never be written under a newly logged-in account.
        await cachePut(read.key, response.data)
        scheduleReplayOutboxToCache()
      }
      return response
    },
    async (error: AxiosError) => {
      finishWrite(error.config)
      if (axios.isCancel(error)) return Promise.reject(error)
      const { config } = error
      if (!config) {
        reportWebApiError(undefined)
        return Promise.reject(error)
      }
      if (staleSession(config)) return Promise.reject(cancelledSession(config))
      const read = reads.get(config)
      if (read && read.prefix !== userCachePrefix()) return Promise.reject(error)
      reportWebApiError(error, diagnosticScopes.get(config))
      const guestScope = guestDiagnosticScopes.get(config)
      if (guestScope && isGuestWebLogin()) guestWebDiagnostics.capture('api', error, undefined, guestScope)

      // Server unreachable (network, timeout, abort — any request without an HTTP response):
      // serve the last saved response from the cache (same { data, error } format). Read-time
      // overlay: before reading we apply unsynchronized mutations on top of the warmed cache.
      // The web never hydrates an old browser profile after a failed HTTP request.
      if (!error.response && config.headers?.get('X-View-User-ID')) return Promise.reject(error)
      if (!error.response) {
        if ((config.method ?? 'get').toLowerCase() === 'get' && platformCapabilities.kind !== 'web') {
          await prepareCacheOverlay()
          if (read?.prefix !== userCachePrefix()) return Promise.reject(error)
          const key = read.key
          let cached = await cacheGet<unknown>(key)
          // The exact key may not match (a GET with a date window depends on "today"
          // and differs after warmup) — look up the fresh response by endpoint.
          if (cached == null) {
            const pathname = (() => {
              try {
                return new URL(key).pathname
              } catch {
                return key.split('?')[0]
              }
            })()
            cached = await cacheGetByPath<unknown>(pathname)
          }
          if (read.prefix !== userCachePrefix()) return Promise.reject(error)
          if (cached != null) {
            isOffline.value = true
            console.log('[offline]', diagnosticEvent('cache-hit'))
            return {
              __erpLocalSnapshot: true,
              data: cached,
              status: 200,
              statusText: 'OK',
              headers: {},
              config,
              request: error.request,
            }
          }
          ;(error as AxiosError & { message: string }).message = t('offline.noCachedData')
          console.log('[offline]', diagnosticEvent('cache-miss'))
        }
        if (platformCapabilities.kind === 'web') { isOffline.value = true; backendReachability.value = 'unreachable' }
        console.error('[http]', diagnosticEvent('http-network', error))
        return Promise.reject(error)
      }

      const { response } = error
      if (response && response.status < 500 && platformCapabilities.kind === 'web' && !AUTH_PATHS.some(path => config.url?.includes(path))) {
        isOffline.value = false
        backendReachability.value = 'reachable'
      }
      if (!response) {
        return Promise.reject(error)
      }

      // Substitute the local error text from the response body ({ data, error })
      // instead of "Request failed with status code …" so the store shows the reason.
      if (response.status >= 400) {
        const body = response.data as { error?: { message?: string; code?: string | number } } | undefined
        if (body?.error) {
          ;(error as AxiosError & { message: string }).message = apiErrorMessage(body.error)
        }
      }

      // Global error notification for FAILED MUTATIONS (non-GET). Reads keep
      // their inline/empty-state rendering — no toast — so background refreshes
      // stay silent; the auth machinery owns the 401 UX (refresh, redirect to
      // login) and silent-flagged requests (outbox flush) handle their own
      // feedback. The message priority: backend body → axios text.
      if (
        response.status >= 400 &&
        response.status !== 401 &&
        (config.method ?? 'get').toLowerCase() !== 'get' &&
        !(config as SilentConfig).silentError &&
        !AUTH_PATHS.some((path) => (config.url ?? '').includes(path))
      ) {
        const body = response.data as { error?: { message?: string; code?: string | number } } | undefined
        notifyError(apiErrorMessage(body?.error, error.message))
      }

      if (desktopSession && response.status === 401) {
        redirectToLogin()
        return Promise.reject(error)
      }
      if (response.status !== 401) {
        return Promise.reject(error)
      }

      const url = config.url ?? ''
      if (AUTH_PATHS.some((path) => url.includes(path))) {
        return Promise.reject(error)
      }

      // The user explicitly logged out: do not try to restore the session.
      // The refresh cookie is already revoked by the server, /auth/refresh would return 401,
      // and reusing a revoked token is treated by the server as
      // reuse (revoking ALL user sessions) — plus the UI would show a false
      // "Session expired" instead of the expected "logged out" state.
      if (isLoggedOut()) {
        // The router must see the cleared in-memory state before entering /login.
        await ensureAutoSession()
        redirectToLogin()
        return Promise.reject(error)
      }

      if ((config as RetryableConfig)._retried) {
        return Promise.reject(error)
      }

      // A delayed 401 can belong to a request sent before session restoration.
      const sent = String(config.headers.get('Authorization') ?? '')
      if (accessTokenExpired() || sent === `Bearer ${getAccessToken()}`) {
        refreshing ??= ensureAutoSession().finally(() => {
          refreshing = null
        })
        const renewed = await refreshing
        if (staleSession(config)) return Promise.reject(cancelledSession(config))
        if (!renewed) {
          redirectToLogin()
          return Promise.reject(error)
        }
      }

      // Never retry with an EMPTY bearer: the server answers «invalid
      // authorization format» (INVALID_TOKEN) and the UI shows a misleading
      // «Сессия истекла». If no token could be restored, send the user to the
      // login page instead of firing a request that is guaranteed to fail.
      if (staleSession(config)) return Promise.reject(cancelledSession(config))
      const token = getAccessToken()
      if (!token) {
        redirectToLogin()
        return Promise.reject(error)
      }

      ;(config as RetryableConfig)._retried = true
      config.headers = config.headers ?? {}
      delete config.headers['authorization']
      config.headers['Authorization'] = `Bearer ${token}`
      return axios(config)
    },
  )
}
