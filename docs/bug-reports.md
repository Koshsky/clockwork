# Bug reports

The bug icon on the right edge opens a draft in
[Clockwork GitHub Issues](https://github.com/Koshsky/clockwork/issues/new) on the
sign-in screen and in the web and desktop app. Electron opens the system browser.
Add a description and reproduction steps in GitHub, review the draft, and submit
it there. A GitHub account is required to publish an issue.

The draft includes a short environment summary and recent allowlisted error
codes from the current client context. The encoded link is bounded. Keep account
information, credentials, server addresses and private logs out of the public
issue. The link carries no full logs, request IDs, application data or files.

## Deployment compatibility

Backend 1.8.1 uses the migration history through V15. Repositories running this
version no longer apply the bug-report migrations. The demo database used by
backend 1.8.0 already has V17 and requires a separate database transition before
it can run 1.8.1. Preserve existing records and backups when planning that work.
Older web and desktop clients still use the legacy reporting API. Update them
before switching the backend if users need uninterrupted issue reporting.
