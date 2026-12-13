-- name: GetActivePersonalPodOwner :one
SELECT name, external_id FROM principals
WHERE id = $1 AND principal_type = 'user' AND retired_at IS NULL AND status IS TRUE;

-- name: GetPersonalPodByUser :one
SELECT id, folder_id, personal_router_id, network_number, clone_target_key
FROM pod_network_allocations
WHERE kind = 'personal_pod' AND personal_owner_id = sqlc.arg(user_principal_id)::uuid;

-- name: InsertPersonalPod :one
WITH candidate AS (
    SELECT n::INTEGER AS network_number
    FROM generate_series(sqlc.arg(min_network_number)::INTEGER, sqlc.arg(max_network_number)::INTEGER) AS n
    WHERE NOT EXISTS (
        SELECT 1
        FROM pod_network_unavailable_numbers unavailable
        WHERE unavailable.clone_target_key = sqlc.arg(clone_target_key)
          AND unavailable.network_number = n
    )
    ORDER BY n
    LIMIT 1
)
INSERT INTO pod_network_allocations (
    id, kind, personal_owner_id, folder_id, network_number, network_profile_key, clone_target_key
)
SELECT sqlc.arg(id), 'personal_pod', sqlc.arg(user_principal_id)::uuid, sqlc.arg(folder_id),
       candidate.network_number, 'lan-router-v1', sqlc.arg(clone_target_key)
FROM candidate
RETURNING id, network_number;

-- name: SetPersonalPodRouterInventoryItem :execrows
UPDATE pod_network_allocations
SET personal_router_id = sqlc.arg(inventory_item_id)::uuid
WHERE id = sqlc.arg(personal_pod_id) AND kind = 'personal_pod';
