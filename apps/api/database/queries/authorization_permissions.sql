-- name: ListEffectiveManagementPermissionKeys :many
SELECT DISTINCT permission_key::text AS permission_key
FROM management_permission_grants
WHERE group_principal_id = ANY(sqlc.arg(subject_ids)::uuid[])
ORDER BY permission_key;

-- name: GetRealmSubjectIDs :many
SELECT id FROM principals
WHERE retired_at IS NULL AND provider_type = 'proxmox'
  AND principal_type = 'group' AND external_id = ANY(sqlc.arg(group_names)::text[])
UNION
SELECT id FROM principals WHERE reserved_key = 'all-users';
