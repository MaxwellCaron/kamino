-- name: ListPublishedPods :many
SELECT
    pp.id,
    pp.title,
    pp.slug,
    pp.description,
    pp.image_url,
    pp.status,
    pp.source_folder_id,
    source_folder.name AS source_folder_name,
    pp.publisher_principal_id,
    pp.network_profile_key,
    pp.clone_target_key,
    (SELECT count(*)::int FROM cloned_pods cp WHERE cp.pod_id = pp.id) AS clone_count,
    pp.created_at,
    pp.updated_at
FROM published_pods pp
JOIN resource_references source_folder
  ON source_folder.id = pp.source_folder_id
ORDER BY pp.created_at DESC, lower(pp.title) ASC, pp.title ASC;

-- name: ListVisiblePublishedPodsForPrincipal :many
SELECT
    pp.id,
    pp.title,
    pp.slug,
    pp.description,
    pp.image_url,
    pp.status,
    pp.source_folder_id,
    source_folder.name AS source_folder_name,
    pp.publisher_principal_id,
    pp.network_profile_key,
    pp.clone_target_key,
    (SELECT count(*)::int FROM cloned_pods cp WHERE cp.pod_id = pp.id) AS clone_count,
    pp.created_at,
    pp.updated_at
FROM published_pods pp
JOIN resource_references source_folder
  ON source_folder.id = pp.source_folder_id
WHERE pp.status = 'listed'
  AND (
      NOT EXISTS (
          SELECT 1
          FROM published_pod_principals audience
          WHERE audience.relation = 'audience' AND audience.pod_id = pp.id
      )
      OR EXISTS (
          SELECT 1
          FROM published_pod_principals audience
          WHERE audience.relation = 'audience' AND audience.pod_id = pp.id
            AND audience.principal_id = ANY(sqlc.arg(subject_ids)::uuid[])
      )
  )
ORDER BY pp.created_at DESC, lower(pp.title) ASC, pp.title ASC;

-- name: GetPublishedPodByID :one
SELECT
    pp.id,
    pp.title,
    pp.slug,
    pp.description,
    pp.image_url,
    pp.status,
    pp.source_folder_id,
    source_folder.name AS source_folder_name,
    pp.publisher_principal_id,
    pp.network_profile_key,
    pp.clone_target_key,
    (SELECT count(*)::int FROM cloned_pods cp WHERE cp.pod_id = pp.id) AS clone_count,
    pp.created_at,
    pp.updated_at
FROM published_pods pp
JOIN resource_references source_folder
  ON source_folder.id = pp.source_folder_id
WHERE pp.id = $1;

-- name: GetVisiblePublishedPodBySlug :one
SELECT
    pp.id,
    pp.title,
    pp.slug,
    pp.description,
    pp.image_url,
    pp.status,
    pp.source_folder_id,
    source_folder.name AS source_folder_name,
    pp.publisher_principal_id,
    pp.network_profile_key,
    pp.clone_target_key,
    (SELECT count(*)::int FROM cloned_pods cp WHERE cp.pod_id = pp.id) AS clone_count,
    pp.created_at,
    pp.updated_at
FROM published_pods pp
JOIN resource_references source_folder
  ON source_folder.id = pp.source_folder_id
WHERE pp.slug = sqlc.arg(slug)
  AND pp.status = 'listed'
  AND (
      NOT EXISTS (
          SELECT 1
          FROM published_pod_principals audience
          WHERE audience.relation = 'audience' AND audience.pod_id = pp.id
      )
      OR EXISTS (
          SELECT 1
          FROM published_pod_principals audience
          WHERE audience.relation = 'audience' AND audience.pod_id = pp.id
            AND audience.principal_id = ANY(sqlc.arg(subject_ids)::uuid[])
      )
  );

-- name: GetPublishedPodSlugConflict :one
SELECT id
FROM published_pods
WHERE slug = $1
  AND id <> $2
LIMIT 1;

-- name: CreatePublishedPod :one
INSERT INTO published_pods (
    id,
    title,
    slug,
    description,
    image_url,
    status,
    source_folder_id,
    publisher_principal_id,
    network_profile_key,
    clone_target_key
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
RETURNING
    id,
    title,
    slug,
    description,
    image_url,
    status,
    source_folder_id,
    publisher_principal_id,
    network_profile_key,
    clone_target_key,
    created_at,
    updated_at;

-- name: UpdatePublishedPod :one
UPDATE published_pods
SET title = $2,
    slug = $3,
    description = $4,
    image_url = $5,
    status = $6,
    source_folder_id = $7,
    clone_target_key = $8
WHERE id = $1
RETURNING
    id,
    title,
    slug,
    description,
    image_url,
    status,
    source_folder_id,
    publisher_principal_id,
    network_profile_key,
    clone_target_key,
    created_at,
    updated_at;

-- name: UpdatePublishedPodStatus :exec
UPDATE published_pods
SET status = $2
WHERE id = $1;

-- name: GetPublishedPodForDelete :one
SELECT id, source_folder_id, (SELECT count(*)::int FROM cloned_pods WHERE pod_id = published_pods.id) AS clone_count, title
FROM published_pods
WHERE published_pods.id = $1
FOR UPDATE;

-- name: DeletePublishedPod :execrows
DELETE FROM published_pods
WHERE id = $1;

-- name: DeletePublishedPodTasksExcept :exec
DELETE FROM published_pod_tasks
WHERE pod_id = $1
  AND NOT (id = ANY(sqlc.arg(keep_ids)::UUID[]));

-- name: DeletePublishedPodCreators :exec
DELETE FROM published_pod_principals
WHERE relation = 'creator' AND pod_id = $1;

-- name: DeletePublishedPodAudience :exec
DELETE FROM published_pod_principals
WHERE relation = 'audience' AND pod_id = $1;

-- name: DeletePublishedPodVMsExcept :exec
DELETE FROM published_pod_vms
WHERE pod_id = $1
  AND NOT (id = ANY(sqlc.arg(keep_ids)::UUID[]));

-- name: InsertPublishedPodCreator :exec
INSERT INTO published_pod_principals (pod_id, principal_id, sort_order, relation)
VALUES ($1, $2, $3, 'creator');

-- name: InsertPublishedPodAudience :exec
INSERT INTO published_pod_principals (pod_id, principal_id, sort_order, relation)
VALUES ($1, $2, $3, 'audience');

-- name: InsertPublishedPodVM :exec
INSERT INTO published_pod_vms (
    id,
    pod_id,
    source_inventory_item_id,
    name,
    role_id,
    is_router,
    segment_key,
    host_octet,
    sort_order
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: UpdatePublishedPodVM :exec
UPDATE published_pod_vms
SET
    source_inventory_item_id = $3,
    name = $4,
    role_id = $5,
    is_router = $6,
    segment_key = $7,
    host_octet = $8,
    sort_order = $9
WHERE id = $1
  AND pod_id = $2;

-- name: InsertPublishedPodTask :one
INSERT INTO published_pod_tasks (id, pod_id, title, content, sort_order)
VALUES ($1, $2, $3, $4, $5)
RETURNING id;

-- name: OffsetPublishedPodTaskSortOrders :exec
UPDATE published_pod_tasks
SET sort_order = sort_order + sqlc.arg(sort_offset)
WHERE pod_id = sqlc.arg(pod_id);

-- name: UpdatePublishedPodTask :exec
UPDATE published_pod_tasks
SET
    title = $3,
    content = $4,
    sort_order = $5
WHERE id = $1
  AND pod_id = $2;

-- name: InsertPublishedPodTaskQuestion :exec
INSERT INTO published_pod_task_questions (
    id,
    task_id,
    title,
    answer_outline,
    description,
    hint,
    sort_order
) VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: OffsetPublishedPodQuestionSortOrders :exec
UPDATE published_pod_task_questions q
SET sort_order = q.sort_order + sqlc.arg(sort_offset)
FROM published_pod_tasks t
WHERE q.task_id = t.id
  AND t.pod_id = sqlc.arg(pod_id);

-- name: UpdatePublishedPodTaskQuestion :exec
UPDATE published_pod_task_questions
SET
    task_id = $2,
    title = $3,
    answer_outline = $4,
    description = $5,
    hint = $6,
    sort_order = $7
WHERE id = $1;

-- name: DeletePublishedPodQuestionsExcept :exec
DELETE FROM published_pod_task_questions q
USING published_pod_tasks t
WHERE q.task_id = t.id
  AND t.pod_id = $1
  AND NOT (q.id = ANY(sqlc.arg(keep_ids)::UUID[]));

-- name: DeletePrincipalPodQuestionAnswersByQuestionID :exec
DELETE FROM principal_pod_question_answers
WHERE source_question_id = $1;

-- name: ListPublishedPodCreatorsByPodIDs :many
SELECT
    creator.pod_id,
    p.id,
    p.principal_type,
    p.external_id,
    p.name,
    p.full_name,
    p.description,
    creator.sort_order
FROM published_pod_principals creator
JOIN principals p
  ON p.id = creator.principal_id
WHERE creator.relation = 'creator' AND creator.pod_id = ANY(sqlc.arg(pod_ids)::UUID[])
ORDER BY creator.pod_id, creator.sort_order ASC;

-- name: ListPublishedPodAudienceByPodIDs :many
SELECT
    audience.pod_id,
    p.id,
    p.principal_type,
    p.external_id,
    p.name,
    p.full_name,
    p.description,
    audience.sort_order
FROM published_pod_principals audience
JOIN principals p
  ON p.id = audience.principal_id
WHERE audience.relation = 'audience' AND audience.pod_id = ANY(sqlc.arg(pod_ids)::UUID[])
ORDER BY audience.pod_id, audience.sort_order ASC;

-- name: ListPublishedPodVMsByPodIDs :many
SELECT
    id,
    pod_id,
    source_inventory_item_id,
    name,
    role_id,
    is_router,
    segment_key,
    host_octet,
    sort_order
FROM published_pod_vms
WHERE pod_id = ANY(sqlc.arg(pod_ids)::UUID[])
ORDER BY pod_id, sort_order ASC;

-- name: ListPublishedPodTasksByPodIDs :many
SELECT
    id,
    pod_id,
    title,
    content,
    sort_order
FROM published_pod_tasks
WHERE pod_id = ANY(sqlc.arg(pod_ids)::UUID[])
ORDER BY pod_id, sort_order ASC;

-- name: ListPublishedPodQuestionsByTaskIDs :many
SELECT
    id,
    task_id,
    title,
    answer_outline,
    description,
    hint,
    sort_order
FROM published_pod_task_questions
WHERE task_id = ANY(sqlc.arg(task_ids)::UUID[])
ORDER BY task_id, sort_order ASC;

