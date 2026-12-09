-- name: GetActivePersonalPodOwner :one
SELECT name, external_id FROM principals
WHERE id = $1 AND principal_type = 'user' AND retired_at IS NULL AND status IS TRUE;

-- name: GetPersonalPodByUser :one
SELECT
    id,
    user_principal_id,
    folder_id,
    network_number,
    clone_target_key,
    created_at,
    updated_at
FROM personal_pods
WHERE user_principal_id = $1;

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
),
allocation AS (
    INSERT INTO pod_network_allocations (
        network_number,
        kind,
        network_profile_key,
        clone_target_key,
        folder_id
    )
    SELECT
        candidate.network_number,
        'personal_pod',
        'lan-router-v1',
        sqlc.arg(clone_target_key),
        sqlc.arg(folder_id)
    FROM candidate
    RETURNING id, network_number
),
inserted AS (
    INSERT INTO personal_pods (
        id,
        user_principal_id,
        folder_id,
        network_number,
        clone_target_key
    )
    SELECT
        sqlc.arg(id),
        sqlc.arg(user_principal_id),
        sqlc.arg(folder_id),
        allocation.network_number,
        sqlc.arg(clone_target_key)
    FROM allocation
    RETURNING
        id,
        user_principal_id,
        folder_id,
        network_number,
        clone_target_key,
        created_at,
        updated_at
)
SELECT
    inserted.id,
    inserted.user_principal_id,
    inserted.folder_id,
    inserted.network_number,
    inserted.clone_target_key,
    inserted.created_at,
    inserted.updated_at,
    allocation.id AS allocation_id
FROM inserted
JOIN allocation
  ON allocation.network_number = inserted.network_number;

-- name: LinkPersonalPodNetworkAllocation :execrows
UPDATE pod_network_allocations
SET personal_pod_id = sqlc.arg(personal_pod_id)
WHERE id = sqlc.arg(allocation_id)
  AND folder_id = sqlc.arg(folder_id)
  AND kind = 'personal_pod'
  AND personal_pod_id IS NULL;

-- name: SetPersonalPodRouterInventoryItem :execrows
UPDATE pod_network_allocations
SET inventory_item_id = sqlc.arg(inventory_item_id)
WHERE personal_pod_id = sqlc.arg(personal_pod_id)
  AND kind = 'personal_pod';

-- name: GetPersonalPodForInventoryItem :one
WITH RECURSIVE ancestors AS (
    SELECT inventory_items.id, inventory_items.parent_id
    FROM inventory_items
    WHERE inventory_items.id = $1
    UNION ALL
    SELECT ii.id, ii.parent_id
    FROM inventory_items ii
    JOIN ancestors a ON ii.id = a.parent_id
)
SELECT pp.id, pp.user_principal_id, pp.folder_id, pp.network_number
FROM personal_pods pp
JOIN ancestors a ON pp.folder_id = a.id
LIMIT 1;
