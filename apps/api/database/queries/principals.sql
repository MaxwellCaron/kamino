-- name: UpsertSessionPrincipal :one
INSERT INTO principals (principal_type, external_id, name, full_name, description, status)
VALUES ($1, $2, $3, NULLIF(sqlc.arg(full_name)::text, ''), NULLIF(sqlc.arg(description)::text, ''),
        true)
ON CONFLICT (provider_type, principal_type, external_id) WHERE retired_at IS NULL
DO UPDATE SET name = EXCLUDED.name, full_name = EXCLUDED.full_name,
              description = EXCLUDED.description, status = EXCLUDED.status
RETURNING id;

-- name: GetPrincipalByID :one
SELECT id, principal_type, external_id, name, full_name, description
FROM principals
WHERE id = $1 AND retired_at IS NULL;

-- name: GetPrincipalsByIDs :many
SELECT id, principal_type
FROM principals
WHERE id = ANY(sqlc.arg(ids)::UUID[]) AND retired_at IS NULL;

-- name: ListPrincipalDetailsByIDs :many
SELECT id, principal_type, external_id, name, full_name, description
FROM principals
WHERE id = ANY(sqlc.arg(ids)::UUID[]);

-- name: CreatePrincipalReferences :exec
INSERT INTO principals (principal_type, external_id, name)
SELECT sqlc.arg(principal_type)::principal_type, name, name
FROM unnest(sqlc.arg(names)::text[]) AS name
ORDER BY name
ON CONFLICT (provider_type, principal_type, external_id) WHERE retired_at IS NULL DO NOTHING;

-- name: GetPrincipalReferences :many
SELECT id, external_id FROM principals
WHERE provider_type = 'proxmox' AND principal_type = $1 AND retired_at IS NULL
AND external_id = ANY(sqlc.arg(names)::text[]);
