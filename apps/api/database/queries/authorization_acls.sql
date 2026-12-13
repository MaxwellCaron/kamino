-- name: CreateManagementPermissionGrant :exec
INSERT INTO management_permission_grants (
    group_principal_id,
    permission_key
) VALUES ($1, $2)
ON CONFLICT DO NOTHING;

-- name: ListManagementPermissionGrantsForGroup :many
SELECT permission_key
FROM management_permission_grants
WHERE group_principal_id = $1;

-- name: DeleteManagementPermissionGrantsForGroup :exec
DELETE FROM management_permission_grants
WHERE group_principal_id = $1;
