-- name: CreateRequestEvent :one
INSERT INTO request_events (
    request_id,
    event_kind,
    actor_principal_id,
    from_status,
    to_status,
    error_message
) VALUES (
    $1,
    $2,
    $3,
    $4,
    $5,
    $6
)
RETURNING
    id,
    request_id,
    event_kind,
    actor_principal_id,
    from_status,
    to_status,
    error_message,
    created_at;

-- name: SetRequestOutcome :one
UPDATE requests SET status = @outcome,
    executed_at = CASE WHEN @outcome::request_status = 'outcome_unconfirmed' THEN NULL ELSE now() END,
    execution_error = sqlc.narg(error_message)
WHERE id = @id AND status = @previous_status
RETURNING id;

-- name: ListRequestExecutionsForRecovery :many
SELECT r.id, r.kind, r.status, r.task_node, r.task_upid, i.id AS inventory_item_id
FROM requests r
LEFT JOIN inventory_requests ir ON ir.request_id = r.id
LEFT JOIN inventory_items i ON i.id = ir.inventory_item_id
WHERE r.status = 'executing'
   OR (r.status = 'outcome_unconfirmed' AND r.task_upid IS NOT NULL)
ORDER BY r.execution_started_at, r.id;
