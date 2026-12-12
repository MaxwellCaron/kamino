
-- name: GetPrincipalProviderByType :one
SELECT id
FROM principal_providers
WHERE provider_type = $1
LIMIT 1;

-- name: CreatePrincipalProvider :one
INSERT INTO principal_providers (provider_type, name)
VALUES ($1, $2)
ON CONFLICT (provider_type) DO UPDATE SET name = EXCLUDED.name
RETURNING id;

-- name: UpsertSyncedPrincipal :one
INSERT INTO principals (provider_id, principal_type, external_id, name, full_name, description, status, created_at)
VALUES ($1, $2, $3, $4, NULLIF(sqlc.arg(full_name)::text, ''), NULLIF(sqlc.arg(description)::text, ''),
        sqlc.arg(enabled)::boolean, sqlc.arg(created_at))
ON CONFLICT (provider_id, external_id) WHERE retired_at IS NULL
DO UPDATE SET name = EXCLUDED.name, full_name = EXCLUDED.full_name,
              description = EXCLUDED.description, status = EXCLUDED.status
RETURNING id;

-- name: InsertGroupMembership :exec
INSERT INTO group_memberships (group_id, member_id)
VALUES ($1, $2)
ON CONFLICT DO NOTHING;

-- name: GetPrincipalByID :one
SELECT id, provider_id, principal_type, external_id, name, full_name, description
FROM principals
WHERE id = $1 AND retired_at IS NULL;

-- name: GetPrincipalsByIDs :many
SELECT id, principal_type
FROM principals
WHERE id = ANY(sqlc.arg(ids)::UUID[]) AND retired_at IS NULL;

-- name: ListPrincipalDetailsByIDs :many
SELECT id, provider_id, principal_type, external_id, name, full_name, description
FROM principals
WHERE id = ANY(sqlc.arg(ids)::UUID[]);

-- name: DeleteGroupMembership :exec
DELETE FROM group_memberships
WHERE group_id = $1 AND member_id = $2;

-- name: GetUserGroups :many
SELECT p.id, p.principal_type, p.external_id, p.name, p.full_name, p.description
FROM group_memberships gm
JOIN principals p ON p.id = gm.group_id
WHERE gm.member_id = $1
ORDER BY p.name;

-- name: MarkPrincipalMembershipChange :execrows
UPDATE principals SET updated_at = now() WHERE id = $1 AND retired_at IS NULL;

-- name: CreatePrincipalReferences :exec
INSERT INTO principals (provider_id, principal_type, external_id, name)
SELECT sqlc.arg(provider_id)::uuid, sqlc.arg(principal_type)::principal_type, name, name
FROM unnest(sqlc.arg(names)::text[]) AS name
ORDER BY name
ON CONFLICT (provider_id, external_id) WHERE retired_at IS NULL DO NOTHING;

-- name: GetPrincipalReferences :many
SELECT id, external_id FROM principals
WHERE provider_id = $1 AND principal_type = $2 AND retired_at IS NULL
AND external_id = ANY(sqlc.arg(names)::text[]);
