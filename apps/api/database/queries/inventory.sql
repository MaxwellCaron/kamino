
-- name: CreateRootFolder :one
INSERT INTO inventory_items (parent_id, kind, name)
VALUES (NULL, 'folder', $1)
RETURNING id;

-- name: GetChildFolderByName :one
SELECT id
FROM inventory_items
WHERE parent_id = $1
  AND kind = 'folder'
  AND name = $2;

-- name: CreateChildFolder :one
INSERT INTO inventory_items (parent_id, kind, name)
VALUES ($1, 'folder', $2)
RETURNING id;

-- name: CreateVMItem :one
INSERT INTO inventory_items (parent_id, kind, name)
VALUES ($1, 'vm', $2)
RETURNING id;

-- name: GetInventoryItemForUpdate :one
SELECT id, parent_id, kind, name, inherit_permissions, vm_limit
FROM inventory_items
WHERE id = $1
FOR UPDATE;

-- name: UpdateInventoryItemParent :exec
UPDATE inventory_items
SET parent_id = $1
WHERE id = $2;

-- name: UpdateInventoryItemName :exec
UPDATE inventory_items
SET name = $1
WHERE id = $2;

-- name: UpdateInventoryItemInheritance :exec
UPDATE inventory_items
SET inherit_permissions = $1
WHERE id = $2;

-- name: UpdateInventoryFolderVMLimit :exec
UPDATE inventory_items
SET vm_limit = $1
WHERE id = $2
  AND kind = 'folder';

-- name: NormalizeInventoryItemInheritance :execrows
UPDATE inventory_items
SET inherit_permissions = true
WHERE inherit_permissions = false;

-- name: GetProxmoxVMByNodeVMID :one
SELECT pv.inventory_item_id,
       pv.node,
       pv.vmid,
       pv.guest_type,
       pv.upstream_uuid,
       pv.cpu_count,
       pv.memory_mb,
       pv.disk_gb,
       ii.parent_id,
       ii.name
FROM proxmox_vms pv
JOIN inventory_items ii ON ii.id = pv.inventory_item_id
WHERE pv.node = $1 AND pv.vmid = $2;

-- name: GetProxmoxVMByIdentity :one
SELECT pv.inventory_item_id,
       pv.node,
       pv.vmid,
       pv.guest_type,
       pv.upstream_uuid,
       pv.cpu_count,
       pv.memory_mb,
       pv.disk_gb,
       ii.parent_id,
       ii.name
FROM proxmox_vms pv
JOIN inventory_items ii ON ii.id = pv.inventory_item_id
WHERE pv.upstream_uuid = $1 AND pv.vmid = $2;

-- name: GetProxmoxVMByInventoryItemID :one
SELECT inventory_item_id,
       node,
       vmid,
       guest_type,
       upstream_uuid,
       is_template,
       notes,
       cpu_count,
       memory_mb,
       disk_gb,
       observation_status, observed_pool_id
FROM proxmox_vms
WHERE inventory_item_id = $1;

-- name: GetProxmoxVMByInventoryItemIDForUpdate :one
SELECT inventory_item_id,
       node,
       vmid,
       guest_type,
       upstream_uuid,
       is_template,
       notes,
       cpu_count,
       memory_mb,
       disk_gb,
       observation_status, observed_pool_id
FROM proxmox_vms
WHERE inventory_item_id = $1
FOR UPDATE;

-- name: ListReservedProxmoxVMIDs :many
SELECT vmid FROM proxmox_vms
UNION SELECT vmid FROM pod_operation_vms
ORDER BY vmid;

-- name: InsertProxmoxVM :exec
INSERT INTO proxmox_vms (inventory_item_id, node, vmid, guest_type, upstream_uuid, is_template, cpu_count, memory_mb, disk_gb)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: UpdateProxmoxVM :exec
UPDATE proxmox_vms
SET node = $2,
    vmid = $3,
    guest_type = $4,
    upstream_uuid = $5,
    is_template = $6,
    cpu_count = $7,
    memory_mb = $8,
    disk_gb = $9
WHERE inventory_item_id = $1;

-- name: DeleteInventoryItem :exec
DELETE FROM inventory_items WHERE id = $1;

-- name: ListInventoryDeletionBlockersInSubtree :many
WITH RECURSIVE subtree AS (
    SELECT inventory_items.id
    FROM inventory_items
    WHERE inventory_items.id = $1

    UNION ALL

    SELECT child.id
    FROM inventory_items child
    JOIN subtree parent ON child.parent_id = parent.id
)
SELECT pp.source_folder_id AS inventory_item_id,
       'published pod source folder' AS blocker_type,
       pp.title AS blocker_name
FROM published_pods pp
WHERE pp.source_folder_id IN (SELECT id FROM subtree)

UNION ALL

SELECT ppv.source_inventory_item_id AS inventory_item_id,
       'published pod VM' AS blocker_type,
       pp.title || ' / ' || ppv.name AS blocker_name
FROM published_pod_vms ppv
JOIN published_pods pp ON pp.id = ppv.pod_id
WHERE ppv.source_inventory_item_id IN (SELECT id FROM subtree)

UNION ALL

SELECT ir.inventory_item_id AS inventory_item_id,
       'inventory request' AS blocker_type,
       r.kind AS blocker_name
FROM inventory_requests ir
JOIN requests r ON r.id = ir.request_id
WHERE ir.inventory_item_id IN (SELECT id FROM subtree)
ORDER BY blocker_type, blocker_name;

-- name: ListInventoryDeletionBlockersInSubtreeExceptPublishedPod :many
WITH RECURSIVE subtree AS (
    SELECT inventory_items.id
    FROM inventory_items
    WHERE inventory_items.id = $1

    UNION ALL

    SELECT child.id
    FROM inventory_items child
    JOIN subtree parent ON child.parent_id = parent.id
)
SELECT pp.source_folder_id AS inventory_item_id,
       'published pod source folder' AS blocker_type,
       pp.title AS blocker_name
FROM published_pods pp
WHERE pp.source_folder_id IN (SELECT id FROM subtree)
  AND pp.id <> sqlc.arg(excluded_pod_id)

UNION ALL

SELECT ppv.source_inventory_item_id AS inventory_item_id,
       'published pod VM' AS blocker_type,
       pp.title || ' / ' || ppv.name AS blocker_name
FROM published_pod_vms ppv
JOIN published_pods pp ON pp.id = ppv.pod_id
WHERE ppv.source_inventory_item_id IN (SELECT id FROM subtree)
  AND pp.id <> sqlc.arg(excluded_pod_id)

UNION ALL

SELECT ir.inventory_item_id AS inventory_item_id,
       'inventory request' AS blocker_type,
       r.kind AS blocker_name
FROM inventory_requests ir
JOIN requests r ON r.id = ir.request_id
WHERE ir.inventory_item_id IN (SELECT id FROM subtree)
ORDER BY blocker_type, blocker_name;

-- name: UpdateInventoryFolderDetails :exec
UPDATE inventory_items
SET name = $1,
    description = $2
WHERE id = $3
  AND kind = 'folder';

-- name: UpdateInventoryFolderDescription :exec
UPDATE inventory_items
SET description = $1
WHERE id = $2
  AND kind = 'folder';

-- name: GetAllInventoryItems :many
SELECT ii.id, ii.parent_id, ii.kind, ii.name, ii.description, ii.proxmox_pool_id, ii.owns_proxmox_pool,
       ii.vm_limit AS direct_vm_limit,
       (CASE
         WHEN ii.kind = 'folder' THEN COALESCE(inventory_folder_effective_vm_limit(ii.id), 0)
         ELSE 0
       END)::INTEGER AS effective_vm_limit,
       (CASE
         WHEN ii.kind = 'folder' THEN inventory_folder_vm_count(ii.id, NULL)
         ELSE 0
       END)::INTEGER AS vm_count,
       pv.node, pv.vmid, pv.guest_type, pv.is_template, pv.notes, pv.cpu_count, pv.memory_mb, pv.disk_gb,
       pv.upstream_uuid, pv.observed_pool_id, pv.observation_status, pv.last_seen_at, pv.last_checked_at
FROM inventory_items ii
LEFT JOIN proxmox_vms pv ON pv.inventory_item_id = ii.id
ORDER BY
  CASE WHEN ii.kind = 'folder' THEN 0 ELSE 1 END,
  lower(ii.name) ASC,
  ii.name ASC;

-- name: GetInventoryItemByID :one
SELECT ii.id, ii.parent_id, ii.kind, ii.name, ii.description, ii.proxmox_pool_id, ii.owns_proxmox_pool, ii.inherit_permissions,
       ii.vm_limit AS direct_vm_limit,
       (CASE
         WHEN ii.kind = 'folder' THEN COALESCE(inventory_folder_effective_vm_limit(ii.id), 0)
         ELSE 0
       END)::INTEGER AS effective_vm_limit,
       (CASE
         WHEN ii.kind = 'folder' THEN inventory_folder_vm_count(ii.id, NULL)
         ELSE 0
       END)::INTEGER AS vm_count,
       pv.node, pv.vmid, pv.guest_type, pv.is_template, pv.notes, pv.cpu_count, pv.memory_mb, pv.observation_status, pv.last_seen_at, pv.observed_pool_id, pv.disk_gb
FROM inventory_items ii
LEFT JOIN proxmox_vms pv ON pv.inventory_item_id = ii.id
WHERE ii.id = $1;

-- name: UpdateProxmoxVMNotesByItemID :exec
UPDATE proxmox_vms
SET notes = $1
WHERE inventory_item_id = $2;

-- name: EnableProxmoxInventoryImport :exec
SELECT set_config('kamino.proxmox_inventory_import', 'on', true);

-- name: LockGuestObservation :exec
SELECT pg_advisory_xact_lock(1368368975, sqlc.arg(vmid)::integer);

-- name: ListVMObservationsByVMID :many
SELECT * FROM proxmox_vms WHERE vmid = $1 FOR UPDATE;

-- name: RecordPresentGuest :exec
UPDATE proxmox_vms
SET observed_pool_id = sqlc.arg(pool_id),
    observation_status = 'present',
    last_checked_at = sqlc.arg(observed_at)::timestamptz,
    last_seen_at = sqlc.arg(observed_at)::timestamptz
WHERE inventory_item_id = sqlc.arg(item_id);

-- name: RecordGuestObservationStatus :execrows
UPDATE proxmox_vms SET observation_status = sqlc.arg(status),
    last_checked_at = sqlc.arg(checked_at)::timestamptz
WHERE inventory_item_id = sqlc.arg(item_id)
  AND node = sqlc.arg(node) AND vmid = sqlc.arg(vmid)
  AND (last_checked_at IS NULL OR last_checked_at <= sqlc.arg(checked_at)::timestamptz);

-- name: TouchPresentGuests :exec
UPDATE proxmox_vms
SET last_checked_at = sqlc.arg(observed_at)::timestamptz,
    last_seen_at = sqlc.arg(observed_at)::timestamptz
WHERE inventory_item_id = ANY(sqlc.arg(item_ids)::uuid[])
  AND observation_status = 'present'
  AND (last_checked_at IS NULL OR last_checked_at <= sqlc.arg(observed_at)::timestamptz);

-- name: ListGuestObservationReferences :many
SELECT 'pod network assignment'::text AS reason FROM pod_dev_vm_network_assignments
WHERE pod_dev_vm_network_assignments.inventory_item_id = $1
UNION SELECT 'network allocation'::text FROM pod_network_allocations WHERE pod_network_allocations.inventory_item_id = $1
UNION SELECT 'pod clone member'::text FROM cloned_pod_vms WHERE cloned_pod_vms.inventory_item_id = $1
UNION SELECT 'direct ACL'::text FROM inventory_acl_entries WHERE inventory_acl_entries.inventory_item_id = $1
UNION SELECT 'VM operation in progress'::text FROM vm_action_claims WHERE vm_action_claims.inventory_item_id = $1;

-- name: GetBoundFolderForPool :one
SELECT id FROM inventory_items WHERE kind = 'folder' AND proxmox_pool_id = $1;

-- name: SetFolderPoolBinding :one
UPDATE inventory_items
SET proxmox_pool_id = sqlc.narg(pool_id),
    owns_proxmox_pool = @created_pool::boolean OR (proxmox_pool_id IS NOT DISTINCT FROM sqlc.narg(pool_id) AND owns_proxmox_pool)
WHERE id = @folder_id AND kind = 'folder'
RETURNING id;

-- name: GetFolderPoolBinding :one
WITH RECURSIVE ancestors AS (
    SELECT i.id, i.parent_id, i.name, i.proxmox_pool_id, 0 AS depth FROM inventory_items i WHERE i.id = @folder_id AND i.kind = 'folder'
    UNION ALL
    SELECT p.id, p.parent_id, p.name, p.proxmox_pool_id, a.depth + 1 FROM inventory_items p
    JOIN ancestors a ON p.id = a.parent_id
)
SELECT a.proxmox_pool_id AS bound_pool_id,
       COALESCE((SELECT b.proxmox_pool_id FROM ancestors b WHERE b.proxmox_pool_id IS NOT NULL ORDER BY b.depth LIMIT 1), '')::text AS effective_pool_id,
       CASE WHEN a.proxmox_pool_id IS NOT NULL THEN a.proxmox_pool_id
            WHEN a.parent_id IS NULL THEN ''
            ELSE concat_ws('/', (SELECT b.proxmox_pool_id FROM ancestors b
                                 WHERE b.depth > 0 AND b.proxmox_pool_id IS NOT NULL ORDER BY b.depth LIMIT 1), a.name)
       END::text AS suggested_pool_id
FROM ancestors a WHERE a.depth = 0;

-- name: FolderContainsPodOperation :one
WITH RECURSIVE subtree AS (
    SELECT i.id FROM inventory_items i WHERE i.id = @folder_id
    UNION ALL
    SELECT i.id FROM inventory_items i JOIN subtree s ON i.parent_id = s.id
)
SELECT EXISTS(SELECT 1 FROM subtree JOIN pod_operations ON pod_operations.folder_id = subtree.id)::boolean;

-- name: ListProvisioningGuestIDs :many
SELECT DISTINCT vmid FROM pod_operation_vms;

-- name: HasGuestProvisioningOperation :one
SELECT EXISTS (SELECT 1 FROM pod_operation_vms WHERE vmid = $1);
