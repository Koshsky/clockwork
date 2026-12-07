# Bug reports

The bug icon sits against the right edge near the bottom of the web and desktop
app. Open it, enter what went wrong and how to reproduce it, then submit. On the
sign-in screen, the report is anonymous. The form shows what diagnostics it will
attach and displays a receipt such as `CW-1042` after submission. If the connection
fails during sending, retry in the same form to recover the existing receipt.

The snapshot includes the app environment and up to 50 events from the preceding
15 minutes. Events contain controlled action and error codes, routes and request
IDs. Signed-in reports are attributed to the current account. Anonymous reports
exclude account data, sign-in fields and diagnostic history from previous accounts.
Snapshots exclude full logs, credentials, raw URLs and request or response bodies.
Report text and diagnostics are stored on the current Clockwork server.

In the web app, use **Admin → Bug reports**, then open a row or search
by the `CW-…` number. Users with `bug_reports.view` can see the author, report
text, environment and event journal. Anonymous reports are labeled **Anonymous**.
An administrator can grant **View** for
**Bug reports** in the user permission editor.

The server accepts bodies up to 64 KiB and up to five new reports per account
in a ten-minute window. Anonymous submission also has a separate rate limit
by network source. Retrying an existing submission uses its original receipt.
Configure the retention period in the backend settings. It defaults to 30 days.

```yaml
bug_reports:
  retention_days: 30
```

A startup task checks for expired reports, then runs every five minutes. The
technical logs include submission outcomes and cleanup counts. Metrics use
`clockwork_outcomes_total{stage="bug_report"}` and
`clockwork_bug_report_cleanup_duration_seconds`. To investigate an error, find
its request ID in the report journal and search the server request logs for it.

## Deploy and roll back

Deploy the backend first. It applies the additive bug report migrations through
V17 at startup. After the readiness check succeeds, deploy the frontend.
The previous frontend can use the updated backend. If the interface needs a
rollback, select the prior frontend release and keep the updated backend.

Backends with migrations through V16 stop at startup against a V17 database.
A backend rollback that preserves reports needs a tested build compatible with V17,
including its migration source and RBAC policy. The production deploy script
creates a database backup and leaves rollback to the operator. Restoring that
backup would discard reports and other changes written after the backup.
