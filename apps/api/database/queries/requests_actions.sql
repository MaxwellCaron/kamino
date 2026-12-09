-- name: ApproveRequest :one
UPDATE requests
SET
    status = 'executing',
    reviewer_principal_id = $2,
    reviewed_at = now(),
    execution_started_at = now(),
    canceled_at = NULL,
    execution_error = NULL
WHERE id = $1
  AND status = 'pending'
RETURNING
    id,
    family,
    kind,
    requester_principal_id,
    reviewer_principal_id,
    status,
    reviewed_at,
    execution_started_at,
    executed_at,
    canceled_at,
    execution_error,
    created_at,
    updated_at;

-- name: DenyRequest :one
UPDATE requests
SET
    status = 'denied',
    reviewer_principal_id = $2,
    reviewed_at = now(),
    canceled_at = NULL
WHERE id = $1
  AND status = 'pending'
RETURNING
    id,
    family,
    kind,
    requester_principal_id,
    reviewer_principal_id,
    status,
    reviewed_at,
    executed_at,
    canceled_at,
    execution_error,
    created_at,
    updated_at;

-- name: CancelRequest :one
UPDATE requests
SET
    status = 'canceled',
    canceled_at = now()
WHERE id = $1
  AND status = 'pending'
RETURNING
    id,
    family,
    kind,
    requester_principal_id,
    reviewer_principal_id,
    status,
    reviewed_at,
    executed_at,
    canceled_at,
    execution_error,
    created_at,
    updated_at;

-- name: RecordRequestTask :one
UPDATE requests SET task_node = $2, task_upid = $3
WHERE id = $1 AND status = 'executing' AND task_upid IS NULL
RETURNING id;

-- name: SetRequestOutcome :one
UPDATE requests SET status = @outcome,
    executed_at = CASE WHEN @outcome::request_status = 'outcome_unconfirmed' THEN NULL ELSE now() END,
    execution_error = sqlc.narg(error_message)
WHERE id = @id AND status = @previous_status
RETURNING id;

-- name: ListRequestExecutionsForRecovery :many
SELECT r.id, r.kind, r.status, r.requester_principal_id, r.task_node, r.task_upid, ir.inventory_item_id
FROM requests r
LEFT JOIN inventory_requests ir ON ir.request_id = r.id
WHERE r.status = 'executing'
   OR (r.status = 'outcome_unconfirmed' AND r.task_upid IS NOT NULL)
ORDER BY r.execution_started_at, r.id;
