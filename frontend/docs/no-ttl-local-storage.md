# Durable offline storage and session invariant

The web and desktop builds use different storage and session implementations.
This document records the current contract and replaces the earlier shared
IndexedDB architecture.

## Web

- The GET cache is in memory. A reload can discard it, and there is no durable
  mutation queue in the browser.
- The access token stays in memory. The refresh credential is an HttpOnly
  cookie on the same origin; the browser JavaScript cannot read it.
- The web build does not open, replay, prune or clear legacy IndexedDB.

## Electron

- Main owns authentication and HTTP transport; renderers receive only public
  session metadata. The access token stays in main memory. Refresh credentials
  use the OS-protected session vault, with no plaintext fallback.
- Native SQLite storage is scoped by normalized remote server and account ID.
  It persists snapshots, pending intents, receipts and temporary-ID mappings.
  Each local HTTP intent and its optimistic projection are committed atomically
  before acknowledgement to the renderer.
- Logout, account switch and refresh uncertainty preserve unsynchronized
  intents in their original account scope. A server permission revocation
  invalidates cached access while preserving these intents.
- The desktop queue should never delete unresolved operations by age. Retry
  deadlines and snapshot refresh scheduling govern network work, not retention
  of unconfirmed commands. Durable receipt lookup resolves uncertain delivery;
  explicit cancellation includes unsent dependent intents.
- App upgrades preserve compatible SQLite storage. Back up before schema
  upgrades. An incompatible or damaged database must never automatically be
  reset. A legacy IndexedDB importer is outside the desktop storage contract.

## Session expiry and freshness

The backend validates refresh and access token lifetime. Electron may renew an
access token before expiry, and it persists rotation intent before sending a
refresh request so that lost replies cannot cause credential reuse. Web session
renewal uses the same-origin cookie. These maintenance timers are unrelated to
retention of desktop commands.

See the [frontend contributor instructions](../AGENTS.md#desktop-storage) for
storage ownership and platform boundaries, the [desktop documentation](../desktop/README.md)
for packaging and runtime behavior, and the [offline testing instructions](testing-offline-p0.md)
for the earlier manual scenario inventory (historical IndexedDB-specific steps
apply only to the old implementation).
