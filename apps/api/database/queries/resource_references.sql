-- name: ListPoolReferences :many
SELECT id, pool_path, vm_limit FROM resource_references WHERE kind = 'folder';

-- name: ListGuestReferences :many
SELECT g.inventory_item_id, g.vmid, g.upstream_uuid, g.guest_type, r.pool_path
FROM guest_identities g JOIN resource_references r ON r.id = g.inventory_item_id
WHERE g.vmid = ANY(@vmids::integer[]);

-- name: EnsurePoolReference :one
INSERT INTO resource_references(id, kind, name, pool_path, owned)
VALUES (@id, 'folder', @name, @pool_path, @owned)
ON CONFLICT (pool_path) WHERE kind = 'folder' DO UPDATE
SET owned = resource_references.owned OR EXCLUDED.owned
RETURNING id;

-- name: EnsureGuestReference :exec
INSERT INTO resource_references(id, kind, name, pool_path, owned)
VALUES (@id, 'vm', @name, @pool_path, @owned)
ON CONFLICT (id) DO UPDATE SET owned = resource_references.owned OR EXCLUDED.owned
WHERE resource_references.kind = 'vm';

-- name: EnsureGuestIdentity :one
INSERT INTO guest_identities(inventory_item_id, node, vmid, guest_type, upstream_uuid)
VALUES (@id, @node, @vmid, @guest_type, @upstream_uuid)
ON CONFLICT (inventory_item_id) DO UPDATE SET node = EXCLUDED.node
WHERE guest_identities.upstream_uuid = EXCLUDED.upstream_uuid AND guest_identities.vmid = EXCLUDED.vmid
  AND guest_identities.guest_type = EXCLUDED.guest_type
RETURNING inventory_item_id;

-- name: EffectivePoolVMLimit :one
SELECT COALESCE((SELECT vm_limit FROM resource_references
    WHERE kind = 'folder' AND vm_limit IS NOT NULL AND
        (pool_path = '' OR @pool_id::text = pool_path OR starts_with(@pool_id::text, pool_path || '/'))
    ORDER BY length(pool_path) DESC LIMIT 1), 0)::integer;

-- name: DeletePoolReferencesAtPaths :exec
DELETE FROM resource_references WHERE kind = 'folder' AND pool_path = ANY(@pool_paths::text[]);

-- name: MovePoolReferences :exec
UPDATE resource_references
SET pool_path = @new_path::text || substr(pool_path, length(@old_path::text) + 1)
WHERE pool_path = @old_path::text OR starts_with(pool_path, @old_path::text || '/');

-- name: ClearDeletedPoolSettings :exec
UPDATE resource_references SET owned = false, vm_limit = NULL
WHERE id = @id AND kind = 'folder' AND pool_path = @pool_id;
