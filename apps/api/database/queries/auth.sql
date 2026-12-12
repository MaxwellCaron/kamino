-- name: CreateAuthSession :execrows
INSERT INTO auth_sessions (
    id,
    principal_id,
    token_hash,
    family_id,
    user_agent,
    ip_address,
    expires_at, provider_ticket
)
SELECT sqlc.arg(id), sqlc.arg(principal_id)::uuid, sqlc.arg(token_hash), sqlc.arg(family_id),
       sqlc.narg(user_agent), sqlc.narg(ip_address), sqlc.arg(expires_at), sqlc.narg(provider_ticket)
FROM (
    SELECT p.id FROM principals p
    WHERE p.id = sqlc.arg(principal_id) AND p.retired_at IS NULL AND p.status IS TRUE AND p.principal_type = 'user'
    FOR SHARE
) AS active;

-- name: GetAuthSessionByTokenHashForUpdate :one
SELECT
    id,
    principal_id,
    token_hash,
    family_id,
    replaced_by_session_id,
    user_agent,
    ip_address,
    created_at,
    last_used_at,
    expires_at,
    revoked_at, provider_ticket
FROM auth_sessions
WHERE token_hash = $1
  AND EXISTS (SELECT 1 FROM principals p WHERE p.id = auth_sessions.principal_id
              AND p.status IS TRUE AND p.retired_at IS NULL FOR SHARE)
FOR UPDATE;

-- name: RevokeAuthSessionFamily :execrows
UPDATE auth_sessions
SET revoked_at = COALESCE(revoked_at, now()), provider_ticket = NULL
WHERE family_id = $1
  AND revoked_at IS NULL;

-- name: RotateAuthSession :exec
UPDATE auth_sessions
SET
    revoked_at = now(),
    provider_ticket = NULL,
    replaced_by_session_id = $2,
    user_agent = $3,
    ip_address = $4,
    last_used_at = now()
WHERE id = $1;

-- name: UpdateAuthSessionLastUsed :exec
UPDATE auth_sessions
SET last_used_at = now()
WHERE id = $1;

-- name: IsAuthSessionActive :one
SELECT EXISTS (
    SELECT 1
    FROM auth_sessions
    WHERE auth_sessions.id = $1
      AND auth_sessions.principal_id = $2
      AND revoked_at IS NULL
      AND expires_at > now()
      AND EXISTS (SELECT 1 FROM principals p WHERE p.id = auth_sessions.principal_id
                  AND p.status IS TRUE AND p.retired_at IS NULL)
) AS active;

-- name: IsAuthSessionFamilyActiveForSession :one
-- Validates that the anchor session's family still has an active member.
SELECT EXISTS (
    SELECT 1
    FROM auth_sessions AS anchor
    JOIN auth_sessions AS active
      ON active.family_id = anchor.family_id
     AND active.principal_id = anchor.principal_id
    WHERE anchor.id = $1
      AND anchor.principal_id = $2
      AND active.revoked_at IS NULL
      AND active.expires_at > now()
      AND EXISTS (SELECT 1 FROM principals p WHERE p.id = active.principal_id
                  AND p.status IS TRUE AND p.retired_at IS NULL)
) AS active;

-- name: DeleteExpiredAuthSessions :execrows
DELETE FROM auth_sessions
WHERE auth_sessions.expires_at < sqlc.arg(expired_before);

-- name: GetActiveSessionTicket :one
SELECT s.provider_ticket FROM auth_sessions s
JOIN principals p ON p.id = s.principal_id
WHERE s.id = $1 AND s.principal_id = $2 AND s.revoked_at IS NULL
  AND s.expires_at > now() AND p.retired_at IS NULL AND p.status IS TRUE;

-- name: UpdateSessionTicket :execrows
UPDATE auth_sessions SET provider_ticket = $2 WHERE id = $1 AND revoked_at IS NULL;
