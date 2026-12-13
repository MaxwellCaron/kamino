-- name: GetInventoryItemForUpdate :one
SELECT id, kind, pool_path
FROM resource_references
WHERE id = $1
FOR UPDATE;

-- name: UpdateInventoryFolderVMLimit :exec
UPDATE resource_references
SET vm_limit = $1
WHERE id = $2
  AND kind = 'folder';

-- name: GetProxmoxVMByInventoryItemID :one
SELECT g.inventory_item_id, g.vmid, g.upstream_uuid, g.guest_type, r.pool_path
FROM guest_identities g JOIN resource_references r ON r.id = g.inventory_item_id
WHERE g.inventory_item_id = $1;

-- name: ListReservedProxmoxVMIDs :many
SELECT vmid FROM guest_identities
UNION SELECT vmid FROM pod_operation_vms
ORDER BY vmid;

-- name: DeleteInventoryItem :exec
DELETE FROM resource_references WHERE id = $1;

-- name: ListInventoryDeletionBlockersInSubtree :many
SELECT pp.source_folder_id AS inventory_item_id,
       'published pod source folder' AS blocker_type,
       pp.title AS blocker_name
FROM published_pods pp
WHERE pp.source_folder_id IN (SELECT resource_scope_ids(@id))

UNION ALL

SELECT ppv.source_inventory_item_id AS inventory_item_id,
       'published pod VM' AS blocker_type,
       pp.title || ' / ' || ppv.name AS blocker_name
FROM published_pod_vms ppv
JOIN published_pods pp ON pp.id = ppv.pod_id
WHERE ppv.source_inventory_item_id IN (SELECT resource_scope_ids(@id))

ORDER BY blocker_type, blocker_name;

-- name: ListInventoryDeletionBlockersInSubtreeExceptPublishedPod :many
SELECT pp.source_folder_id AS inventory_item_id,
       'published pod source folder' AS blocker_type,
       pp.title AS blocker_name
FROM published_pods pp
WHERE pp.source_folder_id IN (SELECT resource_scope_ids(@id))
  AND pp.id <> sqlc.arg(excluded_pod_id)

UNION ALL

SELECT ppv.source_inventory_item_id AS inventory_item_id,
       'published pod VM' AS blocker_type,
       pp.title || ' / ' || ppv.name AS blocker_name
FROM published_pod_vms ppv
JOIN published_pods pp ON pp.id = ppv.pod_id
WHERE ppv.source_inventory_item_id IN (SELECT resource_scope_ids(@id))
  AND pp.id <> sqlc.arg(excluded_pod_id)

ORDER BY blocker_type, blocker_name;

-- name: ListDeletionReferences :many
SELECT r.id, r.kind, r.name, r.pool_path, r.owned,
       g.vmid, g.node, g.guest_type, g.upstream_uuid
FROM resource_references r LEFT JOIN guest_identities g ON g.inventory_item_id = r.id
WHERE (r.owned OR r.id = @id) AND r.id IN (SELECT resource_scope_ids(@id));

-- name: DeleteFolderReferences :exec
DELETE FROM resource_references r WHERE (r.owned OR r.id = @id) AND r.id IN (SELECT resource_scope_ids(@id));

-- name: FolderContainsPodOperation :one
SELECT EXISTS(SELECT 1 FROM pod_operations op LEFT JOIN resource_references r ON r.id = op.folder_id
    WHERE op.folder_id = @folder_id OR op.target_pool = @pool_path::text
        OR starts_with(op.target_pool, @pool_path::text || '/')
        OR r.pool_path = @pool_path OR starts_with(r.pool_path, @pool_path::text || '/'))::boolean;
