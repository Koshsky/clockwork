-- Check: whether the token is considered active (revoked_at IS NULL AND expires_at > NOW()).
-- name: FindActiveSession :one
SELECT id, user_id, token_hash, created_at, expires_at, revoked_at, COALESCE(replaced_by, 0)::bigint AS replaced_by
FROM refresh_sessions
WHERE token_hash = @token_hash::text
  AND revoked_at IS NULL
  AND expires_at > NOW()
LIMIT 1;

-- Find a session by hash (including revoked/expired ones — to detect token reuse).
-- name: FindSessionByHash :one
SELECT id, user_id, token_hash, created_at, expires_at, revoked_at, COALESCE(replaced_by, 0)::bigint AS replaced_by
FROM refresh_sessions
WHERE token_hash = @token_hash::text
LIMIT 1;

-- name: LockUserSessions :exec
-- Per-account transaction lock shared by rotation, logout and revocation.
SELECT pg_advisory_xact_lock(hashtextextended(concat('clockwork:refresh-session:', @user_id::bigint), 0));

-- name: FindSessionByReplacedBy :one
-- Find any still-live descendant, including a sibling branch after a benign retry.
WITH RECURSIVE descendants AS (
    SELECT id FROM refresh_sessions WHERE replaced_by = @id::bigint
    UNION
    SELECT s.id FROM refresh_sessions s JOIN descendants d ON s.replaced_by = d.id
)
SELECT s.id, s.user_id, s.token_hash, s.created_at, s.expires_at, s.revoked_at, COALESCE(s.replaced_by, 0)::bigint AS replaced_by
FROM refresh_sessions s JOIN descendants d ON s.id = d.id
WHERE s.revoked_at IS NULL AND s.expires_at > NOW()
ORDER BY s.id
LIMIT 1;

-- name: CreateSession :one
INSERT INTO refresh_sessions (user_id, token_hash, expires_at, replaced_by)
VALUES (@user_id::bigint, @token_hash::text, @expires_at, @replaced_by)
RETURNING id, user_id, token_hash, created_at, expires_at, revoked_at, COALESCE(replaced_by, 0)::bigint AS replaced_by;

-- name: RevokeSession :exec
UPDATE refresh_sessions
SET revoked_at = NOW()
WHERE id = @id::bigint
  AND revoked_at IS NULL;

-- name: RevokeSessionFamily :exec
-- Logout also revokes replacements created before its account lock was acquired.
WITH RECURSIVE ancestors AS (
    SELECT id, replaced_by FROM refresh_sessions WHERE id = @id::bigint
    UNION
    SELECT s.id, s.replaced_by FROM refresh_sessions s JOIN ancestors a ON s.id = a.replaced_by
), descendants AS (
    SELECT id FROM ancestors
    UNION
    SELECT s.id FROM refresh_sessions s JOIN descendants d ON s.replaced_by = d.id
)
UPDATE refresh_sessions SET revoked_at = NOW()
WHERE id IN (SELECT id FROM descendants) AND revoked_at IS NULL;

-- name: RevokeAllUserSessions :exec
UPDATE refresh_sessions
SET revoked_at = NOW()
WHERE user_id = @user_id::bigint
  AND revoked_at IS NULL;

-- name: DeleteExpiredSessions :exec
DELETE FROM refresh_sessions
WHERE expires_at < @older_than::timestamptz;