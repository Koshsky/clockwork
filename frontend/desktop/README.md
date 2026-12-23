# MVS ERP — desktop wrapper (Electron)

Wraps the built vite frontend (`dist/`) into a native desktop application
(Windows / macOS / Linux). The app works online and offline through the native SQLite store and
connects to a backend selected in the desktop settings.

## How it works

- `main.js` (main process) starts a local HTTP server on `127.0.0.1` serving
  `../dist` (the built frontend). This is required because the frontend relies
  on root paths `/precache-manifest.json`, `/assets/*` — over `http` they work
  without code changes (unlike `file://`).
- `preload.js` exposes a minimal `window.erpDesktop` API to the renderer via
  `contextBridge` (typed session, business operations, queue and diagnostics IPC).
- Offline snapshots and the mutation queue belong to the main-owned SQLite
  storage worker. The renderer uses the committed projections; all server
  requests and session credentials stay in main. There is no Service Worker.

## Building

`build-portable.sh` is the recommended way: it **always rebuilds** the
frontend from sources, so the release never embeds a stale `dist/` (see
"Always fresh" below). A manual frontend build is needed only for the plain
`npm run dist*` paths:

```bash
cd ../            # services/frontend
node scripts/build-renderer.cjs desktop # → dist/ (only for plain `npm run dist*`)
```

Then build the installers (from `desktop/`):

```bash
npm install        # electron + electron-builder (already in devDependencies)
npm run dist       # all platforms
npm run dist:win   # Windows only (NSIS .exe)
npm run dist:mac   # macOS (dmg + zip)
npm run dist:linux # Linux (AppImage + deb)
```

Ready artifacts go to `release/` (plain `npm run dist` writes to the `release/`
root); `build-portable.sh` additionally lays out each release into a
**per-version directory** `release/<version>/`.

### Always fresh — no cache in build-portable.sh

`build-portable.sh` never reuses a previously built `services/frontend/dist/`;
the Electron wrapper embeds `dist/` into every release (`resources/web` via
`extraResources`), so a reused `dist/` silently shipped an old frontend inside
a new release — the UI kept removed pages and missed recent features while the
artifacts carried the new version. The script therefore:

1. deletes `dist/` and purges the frontend build caches
   (`node_modules/.vite`, `node_modules/.cache`) before every build;
2. builds the web frontend unconditionally with the release version;
3. fails if `dist/precache-manifest.json` was not written with exactly the
   release version (`APP_VERSION` did not reach vite);
4. after packaging, fails if the embedded `resources/web` differs from the
   fresh `dist/`.

The Electron/electron-builder **binary** caches (`desktop/.cache`) are kept on
purpose: they hold tool binaries, not application code.

Useful check when a release "shows old UI": look at
`release/<version>/<app>-unpacked/resources/web/precache-manifest.json` — the
`version` field must equal the release version. A git-hash value (e.g.
`1808c37-mtx0hk8x`) means a stale bundle was embedded.

### Portable + single-file — Windows and Linux

`build-portable.sh` builds a release with a **version**. All artifacts of one
version live in a single directory `release/<version>/`, e.g.:

```
release/1.0.2/
├── MVS ERP-1.0.2-linux-x86_64.AppImage   # Linux single file
├── MVS ERP-1.0.2-win-x64.exe             # Windows single self-contained .exe
├── MVS ERP-1.0.2-win-x64.zip             # Windows portable archive
├── linux-unpacked/                       # Linux portable folder
└── win-unpacked/                         # Windows portable folder
```

Each of the **4 parts** of a release is toggled by its own flag; **Linux is
enabled by default, Windows disabled**. Explicit flags add parts to the Linux
default:

| Part | Artifacts | Flag | Default |
|---|---|---|---|
| Linux portable | `linux-unpacked/` | `--linux-portable` | on |
| Linux single-file | `*-linux-x86_64.AppImage` | `--linux-appimage` | on |
| Windows portable | `win-unpacked/` + `*-win-x64.zip` | `--win-portable` | off |
| Windows single-file | `*-win-x64.exe` (best-effort) | `--win-exe` | off |

Shorthands: `--win` = `--win-portable --win-exe`; `--linux` = both Linux flags.

The **version is shared by the web frontend and the desktop wrapper**. Set it
only in `frontend/package.json`; `npm version patch --no-git-tag-version` also
updates npm's generated lockfile metadata. Finalize both changelogs before a
release. Published versions remain immutable.

The desktop source manifest has no independent version. `desktop/build.cjs`
injects the canonical version into electron-builder's packaged metadata. Builds
do not rewrite tracked manifests, and there is no `--version` override. Vite
reads the same source for `__APP_VERSION__` and `precache-manifest.json`; a supplied
`APP_VERSION` must match it.

```bash
./build-portable.sh --linux         # Linux folder and AppImage
./build-portable.sh --win-portable  # Windows portable archive and folder
./build-portable.sh --win-exe       # Windows single executable
./build-portable.sh --linux --win   # Linux and Windows targets
```

Portable targets do not need wine: `zip`/`dir`/portable/AppImage are built on
a Linux host. The single-file Windows `.exe` (the `portable` target) is built
in a separate invocation; if the environment cannot build it, the script
continues with zip and prints a warning. (The NSIS `.exe` installer is NOT
portable; it needs wine + makensis on Linux — that is a separate
`npm run dist:win`.)

Dev run (without packaging):

```bash
npm start          # opens an Electron window with the locally served dist/
```

## Session restoration and offline data

Electron keeps the access token in main memory and stores the refresh credential
in the OS-protected session vault. Only public identity and session state are
available to renderers over IPC. The password itself is never persisted.

On restart, main may restore the last verified account and renew its session.
An unreachable backend leaves the cached account eligible for offline work. An
uncertain refresh requires a new online login; logout revokes local eligibility.
Account scopes preserve outstanding mutations and their snapshots, so another
account cannot borrow their data or queued edits.

See the [durable storage and session invariant](../docs/no-ttl-local-storage.md)
and [desktop storage instructions](../AGENTS.md#desktop-storage).

## Requirements

- Node.js ≥ 22.12 (for build/packaging).
- Building the macOS installer requires macOS; the Windows .exe is easier to
  build on Windows (electron-builder can cross-build with limitations).
- safeStorage uses the operating system's key store (macOS Keychain, Windows
  DPAPI, Linux keyring). If secure encryption is unavailable, the refresh
  credential is not saved and plaintext storage is never used.
- Temporary npm overrides for `minimatch`, `semver`, `plist`, and `tar` keep
  the build-tool dependencies on patched versions while upstream dependencies
  remain constrained to vulnerable ranges. Re-evaluate the overrides on an
  electron-builder upgrade and require the native storage/ASAR checks across
  macOS, Windows and Linux before release.
