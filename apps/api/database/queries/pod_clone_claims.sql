-- ----------------------------------------------------------------------------
-- Pod clone claims
-- Durable serialization boundary for pod clone/reclone/delete operations.
-- ----------------------------------------------------------------------------

-- name: LockPodCloneClaims :exec
SELECT pg_advisory_xact_lock(hashtextextended(sqlc.arg(pod_id)::uuid::text, 740020004));

-- name: ClaimPodClone :one
INSERT INTO pod_clone_claims (pod_id, user_principal_id, action, actor_principal_id, related_owner_ids)
SELECT sqlc.arg(pod_id), sqlc.arg(user_principal_id), sqlc.arg(action), sqlc.arg(actor_principal_id), sqlc.arg(related_owner_ids)::uuid[]
WHERE NOT EXISTS (
    SELECT 1 FROM pod_clone_claims existing
    WHERE existing.pod_id = sqlc.arg(pod_id)
      AND (existing.user_principal_id = ANY(sqlc.arg(related_owner_ids)::uuid[])
           OR sqlc.arg(user_principal_id) = ANY(existing.related_owner_ids))
)
AND NOT EXISTS (SELECT 1 FROM pod_operations op
                WHERE op.scope = 'clone/' || sqlc.arg(pod_id)::uuid::text || '/' || sqlc.arg(user_principal_id)::uuid::text)
RETURNING pod_id, user_principal_id, action, actor_principal_id, claimed_at;

-- name: PublishedCloneExistsForOwners :one
SELECT EXISTS (SELECT 1 FROM cloned_pods WHERE pod_id = sqlc.arg(pod_id)
               AND user_principal_id = ANY(sqlc.arg(owner_ids)::uuid[]));

-- name: ReleasePodClone :exec
DELETE FROM pod_clone_claims
WHERE pod_id = $1
  AND user_principal_id = $2;

-- name: DeleteAllPodCloneClaims :execrows
DELETE FROM pod_clone_claims;
