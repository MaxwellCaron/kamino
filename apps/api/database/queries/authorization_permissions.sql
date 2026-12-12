-- name: ListEffectiveManagementPermissionKeys :many
SELECT DISTINCT permission_key::text AS permission_key
FROM management_permission_grants
WHERE group_principal_id = ANY(sqlc.arg(subject_ids)::uuid[])
ORDER BY permission_key;

-- name: GetRealmSubjectIDs :many
SELECT id FROM principals
WHERE retired_at IS NULL AND provider_id = sqlc.arg(provider_id)
  AND principal_type = 'group' AND external_id = ANY(sqlc.arg(group_names)::text[])
UNION
SELECT principal_id FROM reserved_principals WHERE reserved_key = 'all-users';

-- name: HasInventoryPermission :one
SELECT has_permission(
    sqlc.arg(principal_id),
    sqlc.arg(inventory_item_id),
    sqlc.arg(required_mask)
);

-- name: HasAnyInventoryPermission :one
SELECT EXISTS (
    SELECT 1
    FROM inventory_items ii
    CROSS JOIN LATERAL (
        SELECT
            gep.allowed_mask::BIGINT AS allowed_mask
        FROM get_effective_permissions(sqlc.arg(principal_id), ii.id) AS gep(allowed_mask, denied_mask)
    ) AS perms
    WHERE ii.kind = 'folder'
      AND (perms.allowed_mask & sqlc.arg(required_mask)::BIGINT) = sqlc.arg(required_mask)::BIGINT
);

-- name: ListEffectivePrincipalIDs :many
SELECT ep.principal_id::UUID
FROM get_user_effective_principals(sqlc.arg(principal_id)) AS ep(principal_id);

