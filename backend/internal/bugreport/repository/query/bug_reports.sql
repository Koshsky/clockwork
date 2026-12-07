-- name: LockBugReportAuthor :exec
SELECT pg_advisory_xact_lock(hashtextextended('clockwork.bug_reports:' || sqlc.arg(actor_id)::bigint::text, 0));

-- name: FindBugReportReceipt :one
SELECT id, content_hash
FROM bug_reports
WHERE author_id = sqlc.arg(actor_id)::bigint AND client_report_id = sqlc.arg(client_report_id)
FOR SHARE;

-- name: CountRecentBugReports :one
SELECT count(*)
FROM bug_reports
WHERE author_id = sqlc.arg(actor_id)::bigint AND created_at >= statement_timestamp() - sqlc.arg(quota_seconds)::int * interval '1 second';

-- name: InsertBugReport :one
INSERT INTO bug_reports (author_id, client_report_id, content_hash, description, steps, diagnostics)
VALUES (sqlc.arg(actor_id)::bigint, sqlc.arg(client_report_id), sqlc.arg(content_hash),
        sqlc.arg(description), sqlc.arg(steps), sqlc.arg(diagnostics))
RETURNING id;

-- name: LockAnonymousBugReport :exec
SELECT pg_advisory_xact_lock(
    hashtextextended('clockwork.bug_reports.anonymous:' || sqlc.arg(client_report_id)::uuid::text, 0)
);

-- name: FindAnonymousBugReportReceipt :one
SELECT id, content_hash
FROM bug_reports
WHERE anonymous AND client_report_id = sqlc.arg(client_report_id)
FOR SHARE;

-- name: InsertAnonymousBugReport :one
INSERT INTO bug_reports (anonymous, client_report_id, content_hash, description, steps, diagnostics)
VALUES (TRUE, sqlc.arg(client_report_id), sqlc.arg(content_hash),
        sqlc.arg(description), sqlc.arg(steps), sqlc.arg(diagnostics))
RETURNING id;

-- name: CountBugReports :one
SELECT count(*) FROM bug_reports;

-- name: ListBugReports :many
SELECT r.id,
       r.author_id,
       r.anonymous,
       coalesce(concat_ws(' ', u.last_name, u.first_name, u.middle_name), '')::text AS author_name,
       r.created_at,
       left(r.description, 160)::text AS description
FROM bug_reports r
LEFT JOIN users u ON u.id = r.author_id
ORDER BY r.created_at DESC, r.id DESC
LIMIT sqlc.arg(page_limit)::bigint OFFSET sqlc.arg(page_offset)::bigint;

-- name: GetBugReport :one
SELECT r.id,
       r.author_id,
       r.anonymous,
       coalesce(concat_ws(' ', u.last_name, u.first_name, u.middle_name), '')::text AS author_name,
       r.created_at,
       r.description,
       r.steps,
       r.diagnostics
FROM bug_reports r
LEFT JOIN users u ON u.id = r.author_id
WHERE r.id = $1;

-- name: DeleteExpiredBugReports :execrows
DELETE FROM bug_reports
WHERE id IN (
    SELECT expired.id
    FROM bug_reports expired
    WHERE expired.created_at < sqlc.arg(created_before)
    ORDER BY expired.created_at, expired.id
    LIMIT sqlc.arg(batch_size)
    FOR UPDATE SKIP LOCKED
);
