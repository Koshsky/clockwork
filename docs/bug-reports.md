# Bug reports

The bug icon sits against the right edge near the bottom of the web and desktop
app, including on the sign-in screen. Sign in to enter what went wrong and how to
reproduce it. The form shows what diagnostics it will attach. After sending, it
displays a receipt such as `CW-1042`. If the connection fails during sending,
retry in the same form to recover the receipt if the server saved the report.

The snapshot includes the app environment and up to 50 events from the preceding
15 minutes. Events contain controlled action and error codes, routes and request
IDs. Clockwork identifies the author from the authenticated account. Full logs,
credentials, raw URLs and request or response bodies are excluded from the snapshot.
Report text and diagnostics are stored on the current Clockwork server.

In the web app, use **Admin → Bug reports**, then open a row or search
by the `CW-…` number. Users with `bug_reports.view` can see the author, report
text, environment and event journal. An administrator can grant **View** for
**Bug reports** in the user permission editor.

The server accepts bodies up to 64 KiB and up to five new reports per account
in a ten-minute window. Retrying an existing submission uses its original receipt.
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

Deploy the backend first. It applies the additive `V16__bug_reports.sql`
migration at startup. After the readiness check succeeds, deploy the frontend.
The previous frontend can use the updated backend. If the interface needs a
rollback, select the prior frontend release and keep the V16 backend.

The V15 backend stops at startup when the database is on V16. A backend rollback
that preserves reports needs an independently tested build compatible with V16,
including its migration source and RBAC policy. The production deploy script
creates a database backup and leaves rollback to the operator. Restoring that
backup would discard reports and other changes written after the backup.
