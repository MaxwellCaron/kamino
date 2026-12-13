-- name: InsertClonedPodVM :exec
INSERT INTO cloned_pod_vms (
    cloned_pod_id,
    published_pod_vm_id,
    inventory_item_id,
    host_octet,
    sort_order
) VALUES ($1, $2, $3, $4, $5);

-- name: DeleteClonedPodVMs :exec
DELETE FROM cloned_pod_vms
WHERE cloned_pod_id = $1;

-- name: ListClonedPodVMs :many
SELECT member.cloned_pod_id, member.inventory_item_id, spec.name, pool.pool_path,
       member.host_octet, spec.is_router, spec.segment_key
FROM cloned_pod_vms member
JOIN cloned_pods clone ON clone.id = member.cloned_pod_id
JOIN resource_references pool ON pool.id = clone.folder_id
JOIN published_pod_vms spec ON spec.id = member.published_pod_vm_id
WHERE member.cloned_pod_id = ANY(@clone_ids::uuid[])
ORDER BY member.cloned_pod_id, member.sort_order;
