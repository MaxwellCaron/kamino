-- name: BeginPodOperation :one
INSERT INTO pod_operations (kind, scope, folder_id) VALUES ($1, $2, $3)
ON CONFLICT (scope) DO NOTHING RETURNING id;

-- name: SetPodOperationFolder :exec
UPDATE pod_operations SET folder_id = $2 WHERE id = $1;

-- name: EndPodOperation :exec
DELETE FROM pod_operations WHERE id = $1;

-- name: CompletePodOperationReview :execrows
DELETE FROM pod_operations WHERE id = $1 AND needs_review;

-- name: MarkPodOperationForReview :exec
UPDATE pod_operations SET needs_review = true WHERE id = $1;

-- name: MarkInterruptedPodOperations :exec
UPDATE pod_operations SET needs_review = true WHERE NOT needs_review;

-- name: ListPodOperationsForReview :many
SELECT * FROM pod_operations WHERE needs_review ORDER BY started_at;

-- name: RecordPodOperationVM :exec
INSERT INTO pod_operation_vms (operation_id, expected_uuid, source_item_id, action, node, vmid, name, guest_type)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (operation_id, vmid) DO UPDATE SET action = EXCLUDED.action,
    task_node = '', task_upid = '', observation = 'Awaiting provider confirmation';

-- name: RecordPodOperationTask :exec
UPDATE pod_operation_vms SET task_node = $3, task_upid = $4, task_kind = $5
WHERE operation_id = $1 AND vmid = $2;

-- name: RecordPodOperationInventory :exec
UPDATE pod_operation_vms SET inventory_item_id = $3 WHERE operation_id = $1 AND vmid = $2;

-- name: DeletePodOperationVM :exec
DELETE FROM pod_operation_vms WHERE operation_id = $1 AND vmid = $2;

-- name: ListPodOperationVMs :many
SELECT * FROM pod_operation_vms WHERE operation_id = $1 ORDER BY vmid;

-- name: ObservePodOperationVM :exec
UPDATE pod_operation_vms SET observation = $3 WHERE operation_id = $1 AND vmid = $2;

-- name: ListPodsWithUnavailableTemplates :many
SELECT p.id FROM published_pods p
WHERE p.id = ANY(sqlc.arg(pod_ids)::uuid[])
AND (NOT EXISTS (SELECT 1 FROM published_pod_vms v WHERE v.pod_id = p.id)
     OR EXISTS (
        SELECT 1 FROM published_pod_vms v
        LEFT JOIN proxmox_vms vm ON vm.inventory_item_id = CASE WHEN v.is_router
            THEN sqlc.arg(router_template_id)::uuid ELSE v.source_inventory_item_id END
        WHERE v.pod_id = p.id AND (vm.inventory_item_id IS NULL OR vm.observation_status <> 'present' OR NOT vm.is_template)
     ));

-- name: PodOperationScopeBusy :one
SELECT EXISTS(SELECT 1 FROM pod_operations WHERE scope = $1);

-- name: PublicationHasPendingClones :one
SELECT EXISTS(SELECT 1 FROM pod_operations WHERE starts_with(scope, 'clone/' || sqlc.arg(pod_id)::uuid::text || '/'));

-- name: ListUnfinishedCloneOperations :many
SELECT cp.id, op.needs_review
FROM cloned_pods cp JOIN pod_operations op ON op.folder_id = cp.folder_id
WHERE cp.id = ANY(sqlc.arg(clone_ids)::uuid[]);
