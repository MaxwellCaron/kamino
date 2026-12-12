-- name: ListNativeFolderReferences :many
SELECT id, name, proxmox_pool_id, vm_limit
FROM inventory_items
WHERE kind = 'folder' AND (proxmox_pool_id IS NOT NULL OR (parent_id IS NULL AND name = 'Proxmox'));

-- name: ListNativeGuestReferences :many
SELECT inventory_item_id, vmid, upstream_uuid, observation_status
FROM proxmox_vms
WHERE vmid = ANY(sqlc.arg(vmids)::integer[])
ORDER BY vmid, (observation_status = 'present') DESC, inventory_item_id;

-- name: EnsureNativeFolderReference :exec
INSERT INTO inventory_items (id, parent_id, kind, name, proxmox_pool_id)
VALUES (@id, sqlc.narg(parent_id), 'folder', @name, sqlc.narg(pool_id))
ON CONFLICT DO NOTHING;

-- name: EnsureNativeGuestReference :exec
INSERT INTO inventory_items (id, parent_id, kind, name)
VALUES (@id, @parent_id, 'vm', @name)
ON CONFLICT (id) DO NOTHING;

-- name: EnsureNativeGuestIdentity :one
INSERT INTO proxmox_vms (inventory_item_id, node, vmid, guest_type, upstream_uuid, is_template, observed_pool_id, last_seen_at)
VALUES (@id, @node, @vmid, @guest_type, @upstream_uuid, @is_template, @observed_pool_id, now())
ON CONFLICT (inventory_item_id) DO UPDATE SET node = EXCLUDED.node
WHERE proxmox_vms.upstream_uuid = EXCLUDED.upstream_uuid
RETURNING inventory_item_id;

-- name: NativeFolderEffectiveLimit :one
SELECT COALESCE((
    SELECT vm_limit
    FROM inventory_items
    WHERE kind = 'folder' AND vm_limit IS NOT NULL
      AND (@pool_id::text = proxmox_pool_id OR starts_with(@pool_id::text, proxmox_pool_id || '/')
           OR (parent_id IS NULL AND name = 'Proxmox'))
    ORDER BY length(proxmox_pool_id) DESC NULLS LAST
    LIMIT 1
), 0)::integer;

-- name: ClearDeletedPoolSettings :exec
UPDATE inventory_items SET owns_proxmox_pool = false, vm_limit = NULL
WHERE id = @id AND proxmox_pool_id = @pool_id;
