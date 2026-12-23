# Content Security Policy

The policy source is `desktop/security.cjs`. Web nginx headers are checked in as
`security-headers.conf`; run `npm run security:csp:sync` after editing the source.
The consistency test fails if these files diverge.

The frontend Dockerfile copies the snippet into nginx. Every location declaring
`add_header` includes it explicitly: nginx 1.28 replaces inherited headers in
these locations. This also preserves CSP on worker scripts, custom assets and
404 responses. An upstream reverse proxy must not replace this policy with a
weaker or incompatible one.

Desktop adds the same security headers through its local HTTP server, including
SPA fallbacks and error responses. The policy and server modules are explicitly
included in the desktop packaging manifest.

## Allowed capabilities

| Capability | Web | Desktop | Reason |
| --- | --- | --- | --- |
| Scripts and workers | Same origin | Same origin | Bundled application code and the local PDF worker fallback |
| Inline scripts, event attributes and eval | Blocked | Blocked | No application feature requires injected JavaScript |
| Styles | Same origin and inline | Same origin and inline | Gantt positioning, themes, DOM snapshots and print-page sizing |
| Images | Same origin, data URLs, service.mvsservice.ru | Same | PNG/SVG snapshots and the existing favicon |
| Fonts | Same origin and data URLs | Same | Bundled fonts and DOM-to-image font embedding |
| Connections | Same origin | Same origin | Web uses its API proxy; Electron main owns requests to the selected backend |
| Child frames | Same origin | Same origin | Printing uses an initial about:blank iframe inheriting the parent policy |
| Embedding the application | Blocked | Blocked | frame-ancestors none and X-Frame-Options DENY |
| Objects and base URL changes | Blocked | Blocked | No corresponding application feature |

The desktop renderer connects only to its local application origin. Backend
selection and remote HTTP(S) requests are owned by Electron main; renderer IPC
uses the native session and business boundaries.

PDF.js receives `isEvalSupported: false`. The policy never needs `unsafe-eval`,
`unsafe-inline` for scripts, broad executable schemes, or `webSecurity: false`.

## Offline behavior

The web build uses an in-memory GET cache and a same-origin HttpOnly refresh
cookie. Electron main owns SQLite snapshots and the durable mutation queue;
refresh credentials use the OS-protected session vault. Neither build registers
a Service Worker. See the [current storage contract](../no-ttl-local-storage.md).

Native desktop delivery tests cover API outages, recovery, lost responses after
backend commits, dependent temporary IDs and durable queue behavior. The desktop
loopback server keeps the application shell available during backend outages.
The web application still requires access to its app-shell assets.

## Verification without a build

- `npm run check`
- `npm run lint`
- `npm run test:stories -- --project unit`
- `npm run test:csp`
- `npm run test:csp:nginx`

The browser tests serve current Vue/TypeScript sources through an isolated Vite
server with **enforced** CSP and HMR disabled. They do not consume or rebuild
`dist`. They check actual PDF preview/download, Ctrl+S/Ctrl+P, printing and image
decoding in the print iframe, days and weeks, local workers, code-injection
probes. The platform-specific follow-up checks exercise web API commands and
native desktop queue delivery against a loopback backend.

Set `ERP_TEST_ENV` or `ERP_TEST_PASSWORD` for local administrator credentials.
`ERP_TEST_API` defaults to `http://127.0.0.1:8080`; only loopback backends are
accepted. The tests create and remove their own backend fixtures.

To run desktop scenarios in native Electron instead of Chromium, set
`ELECTRON_EXECUTABLE` to an installed runtime matching `desktop/package.json`.
The test shell uses the actual desktop preload with context isolation and
sandboxing enabled, and Node integration disabled, in a disposable user-data directory.
No installer or application bundle is built. A missing native runtime means
Chromium checks the desktop policy while Node tests the actual desktop HTTP
handler; it does not count as a native Electron run.

The nginx test starts a disposable container from an existing image, mounts the
current config and tiny static fixtures, checks HTML, SPA routes, assets, workers,
cache headers and errors, and then removes it. `CSP_NGINX_IMAGE` selects the
installed image; no Docker build or production container is involved.

## References

- [MDN: Content Security Policy](https://developer.mozilla.org/en-US/docs/Web/HTTP/Guides/CSP)
- [Electron: security recommendations](https://www.electronjs.org/docs/latest/tutorial/security)
