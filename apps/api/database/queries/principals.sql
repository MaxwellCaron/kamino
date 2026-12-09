
-- name: GetPrincipalProvider :one
SELECT id
FROM principal_providers
WHERE provider_type <> 'system'
LIMIT 1;

-- name: GetPrincipalProviderByType :one
SELECT id
FROM principal_providers
WHERE provider_type = $1
LIMIT 1;

-- name: CreatePrincipalProvider :one
INSERT INTO principal_providers (provider_type, name)
VALUES ($1, $2)
RETURNING id;

-- name: UpsertSyncedPrincipal :one
INSERT INTO principals (provider_id, principal_type, external_id, name, full_name, description, status, created_at)
VALUES ($1, $2, $3, $4, NULLIF(sqlc.arg(full_name)::text, ''), NULLIF(sqlc.arg(description)::text, ''),
        sqlc.arg(enabled)::boolean, sqlc.arg(created_at))
ON CONFLICT (provider_id, external_id) WHERE retired_at IS NULL
DO UPDATE SET name = EXCLUDED.name, full_name = EXCLUDED.full_name,
              description = EXCLUDED.description, status = EXCLUDED.status
RETURNING id;

-- name: UpdatePrincipalProfile :execrows
UPDATE principals SET name = $2, full_name = NULLIF(sqlc.arg(full_name)::text, ''),
    description = NULLIF(sqlc.arg(description)::text, '')
WHERE id = $1 AND retired_at IS NULL;

-- name: RetireMissingPrincipals :execrows
UPDATE principals SET retired_at = now(), status = false
WHERE provider_id = $1 AND retired_at IS NULL
  AND external_id != ALL(@kept_external_ids::text[]);

-- name: DeleteGroupMembershipsByProvider :exec
DELETE FROM group_memberships
WHERE group_id IN (
    SELECT id FROM principals
    WHERE provider_id = $1 AND principal_type = 'group'
);

-- name: InsertGroupMembership :exec
INSERT INTO group_memberships (group_id, member_id)
VALUES ($1, $2)
ON CONFLICT DO NOTHING;

-- name: GetAllUsers :many
SELECT id, external_id, name, full_name, description, created_at, status
FROM principals
WHERE provider_id = $1 AND retired_at IS NULL AND principal_type = 'user'
ORDER BY name;

-- name: GetAllGroups :many
SELECT id, external_id, name, full_name, description, created_at
FROM principals
WHERE provider_id = $1 AND retired_at IS NULL AND principal_type = 'group'
ORDER BY name;

-- name: GetPrincipalByID :one
SELECT id, provider_id, principal_type, external_id, name, full_name, description
FROM principals
WHERE id = $1 AND retired_at IS NULL;

-- name: ListPrincipalDeletionBlockers :many
SELECT reserved_principals.principal_id AS principal_id,
       'reserved principal' AS blocker_type,
       reserved_principals.reserved_key::TEXT AS blocker_name
FROM reserved_principals
WHERE reserved_principals.principal_id = $1

UNION ALL

SELECT requests.requester_principal_id AS principal_id,
       'request requester' AS blocker_type,
       requests.kind AS blocker_name
FROM requests
WHERE requests.requester_principal_id = $1

UNION ALL

SELECT requests.reviewer_principal_id AS principal_id,
       'request reviewer' AS blocker_type,
       requests.kind AS blocker_name
FROM requests
WHERE requests.reviewer_principal_id = $1

UNION ALL

SELECT request_events.actor_principal_id AS principal_id,
       'request event actor' AS blocker_type,
       request_events.event_kind::TEXT AS blocker_name
FROM request_events
WHERE request_events.actor_principal_id = $1

UNION ALL

SELECT published_pods.publisher_principal_id AS principal_id,
       'published pod publisher' AS blocker_type,
       published_pods.title AS blocker_name
FROM published_pods
WHERE published_pods.publisher_principal_id = $1

UNION ALL

SELECT published_pod_creators.principal_id AS principal_id,
       'published pod creator' AS blocker_type,
       published_pods.title AS blocker_name
FROM published_pod_creators
JOIN published_pods ON published_pods.id = published_pod_creators.pod_id
WHERE published_pod_creators.principal_id = $1

UNION ALL

SELECT published_pod_audience.principal_id AS principal_id,
       'published pod audience' AS blocker_type,
       published_pods.title AS blocker_name
FROM published_pod_audience
JOIN published_pods ON published_pods.id = published_pod_audience.pod_id
WHERE published_pod_audience.principal_id = $1

UNION ALL

SELECT cloned_pods.user_principal_id AS principal_id,
       'cloned pod owner' AS blocker_type,
       published_pods.title AS blocker_name
FROM cloned_pods
JOIN published_pods ON published_pods.id = cloned_pods.pod_id
WHERE cloned_pods.user_principal_id = $1

ORDER BY blocker_type, blocker_name;

-- name: GetPrincipalsByIDs :many
SELECT id, principal_type
FROM principals
WHERE id = ANY(sqlc.arg(ids)::UUID[]) AND retired_at IS NULL;

-- name: ListPrincipalDetailsByIDs :many
SELECT id, provider_id, principal_type, external_id, name, full_name, description
FROM principals
WHERE id = ANY(sqlc.arg(ids)::UUID[]);

-- name: GetPrincipalByExternalID :one
SELECT id, provider_id, principal_type, external_id, name, full_name, description
FROM principals
WHERE provider_id = $1 AND external_id = $2 AND retired_at IS NULL;

-- name: UpdatePrincipalStatus :exec
UPDATE principals SET status = $1, updated_at = now() WHERE id = $2;

-- name: RetirePrincipal :exec
UPDATE principals SET retired_at = now(), status = false WHERE id = $1 AND retired_at IS NULL;

-- name: GetGroupMembers :many
SELECT p.id, p.principal_type, p.external_id, p.name, p.full_name, p.description
FROM group_memberships gm
JOIN principals p ON p.id = gm.member_id
WHERE gm.group_id = $1
ORDER BY p.name;

-- name: DeleteGroupMembership :exec
DELETE FROM group_memberships
WHERE group_id = $1 AND member_id = $2;

-- name: GetUserGroups :many
SELECT p.id, p.principal_type, p.external_id, p.name, p.full_name, p.description
FROM group_memberships gm
JOIN principals p ON p.id = gm.group_id
WHERE gm.member_id = $1
ORDER BY p.name;

-- name: TryLockPrincipalSync :one
SELECT pg_try_advisory_xact_lock(740020005)::boolean AS locked;

-- name: MarkPrincipalMembershipChange :execrows
UPDATE principals SET updated_at = now() WHERE id = $1 AND retired_at IS NULL;
