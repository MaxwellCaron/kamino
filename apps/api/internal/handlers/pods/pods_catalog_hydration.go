package pods

import (
	"context"
	"fmt"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/proxmoxinventory"
	"github.com/google/uuid"
)

func (h *PodsHandler) hydratePublishedPodClones(
	ctx context.Context,
	q *database.Queries,
	podID uuid.UUID,
) ([]publishedPodCloneResponse, error) {
	summaries, err := q.ListClonedPodSummariesByPodID(ctx, podID)
	if err != nil {
		return nil, err
	}
	if len(summaries) == 0 {
		return []publishedPodCloneResponse{}, nil
	}

	cloneIDs := make([]uuid.UUID, 0, len(summaries))
	for _, s := range summaries {
		cloneIDs = append(cloneIDs, s.ID)
	}

	runtimeByClone, err := h.cloneRuntimeByID(ctx, q, cloneIDs)
	if err != nil {
		return nil, err
	}

	targetsByKey, reqErr := h.podCloneTargetsByKey(ctx)
	if reqErr != nil {
		return nil, reqErr
	}

	response := make([]publishedPodCloneResponse, 0, len(summaries))
	for _, s := range summaries {
		target, ok := targetsByKey[s.CloneTargetKey]
		if !ok {
			return nil, fmt.Errorf("clone %s references unknown clone target %q", s.ID, s.CloneTargetKey)
		}
		network, err := h.buildPodNetworkMetadata(target, s.NetworkProfileKey, s.NetworkNumber)
		if err != nil {
			return nil, fmt.Errorf("clone %s network metadata: %w", s.ID, err)
		}

		response = append(response, publishedPodCloneResponse{
			ID:    s.ID,
			PodID: s.PodID,
			Owner: publishedPodCloneOwnerResponse{
				ID:          s.UserPrincipalID,
				Type:        string(s.PrincipalType),
				Label:       s.UserLabel,
				Description: s.UserDescription,
			},
			ClonedAt:  s.CreatedAt.Time,
			UpdatedAt: s.UpdatedAt.Time,
			Status:    runtimeByClone[s.ID].status,
			Network:   network,
			VMCount:   runtimeByClone[s.ID].vmCount,
			QuestionSummary: newPodQuestionSummaryResponse(
				s.QuestionTotal,
				s.QuestionAnswered,
			),
		})
	}

	return response, nil
}

func (h *PodsHandler) publishedTemplates(ctx context.Context, q *database.Queries, ids []uuid.UUID) (map[uuid.UUID]bool, map[uuid.UUID]proxmoxinventory.Item, error) {
	rows, err := q.ListPodTemplateReferences(ctx, database.ListPodTemplateReferencesParams{PodIds: ids, RouterTemplateID: h.RouterTemplateItemID})
	if err != nil {
		return nil, nil, err
	}
	snapshot, err := h.Authz.Resources.List(ctx)
	if err != nil {
		return nil, nil, err
	}
	templateIDs := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		templateIDs = append(templateIDs, row.ItemID)
	}
	items, err := h.Authz.Resources.VerifiedGuests(ctx, snapshot, templateIDs)
	if err != nil {
		return nil, nil, err
	}
	// The configured router acquires its first identity pin during provisioning.
	if router, err := snapshot.Item(h.RouterTemplateItemID); err == nil && router.Guest != nil && router.UpstreamUUID == uuid.Nil {
		items[router.ID] = router
	}
	unavailable := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		unavailable[id] = true
	}
	for _, row := range rows {
		delete(unavailable, row.PodID)
	}
	for _, row := range rows {
		if item, ok := items[row.ItemID]; !ok || !item.Guest.IsTemplate() {
			unavailable[row.PodID] = true
		}
	}
	return unavailable, items, nil
}

func (h *PodsHandler) hydrateCatalogSummaries(
	ctx context.Context,
	q *database.Queries,
	bases []publishedPodBase,
) ([]catalogPodSummaryResponse, error) {
	if len(bases) == 0 {
		return []catalogPodSummaryResponse{}, nil
	}

	podIDs := make([]uuid.UUID, 0, len(bases))
	for _, pod := range bases {
		podIDs = append(podIDs, pod.ID)
	}

	unavailable, _, err := h.publishedTemplates(ctx, q, podIDs)
	if err != nil {
		return nil, err
	}
	creators, err := q.ListPublishedPodCreatorsByPodIDs(ctx, podIDs)
	if err != nil {
		return nil, err
	}

	creatorsByPod := make(map[uuid.UUID][]publishedPodPrincipalResponse, len(bases))
	for _, row := range creators {
		creatorsByPod[row.PodID] = append(creatorsByPod[row.PodID], publishedPrincipalFromCreator(row))
	}

	response := make([]catalogPodSummaryResponse, 0, len(bases))
	for _, base := range bases {
		response = append(response, catalogPodSummaryResponse{
			TemplatesUnavailable: unavailable[base.ID],
			ID:                   base.ID,
			Title:                base.Title,
			Slug:                 base.Slug,
			Description:          base.Description,
			Image:                base.ImageURL,
			Creators:             nonNilPrincipals(creatorsByPod[base.ID]),
			CreatedAt:            base.CreatedAt,
			CloneCount:           base.CloneCount,
		})
	}

	return response, nil
}

func (h *PodsHandler) hydrateCatalogDetail(
	ctx context.Context,
	q *database.Queries,
	base publishedPodBase,
) (catalogPodDetailResponse, error) {
	podIDs := []uuid.UUID{base.ID}

	unavailable, _, err := h.publishedTemplates(ctx, q, podIDs)
	if err != nil {
		return catalogPodDetailResponse{}, err
	}
	creators, err := q.ListPublishedPodCreatorsByPodIDs(ctx, podIDs)
	if err != nil {
		return catalogPodDetailResponse{}, err
	}
	taskRows, err := q.ListPublishedPodTasksByPodIDs(ctx, podIDs)
	if err != nil {
		return catalogPodDetailResponse{}, err
	}

	creatorResponses := make([]publishedPodPrincipalResponse, 0, len(creators))
	for _, row := range creators {
		creatorResponses = append(creatorResponses, publishedPrincipalFromCreator(row))
	}

	taskIDs := make([]uuid.UUID, 0, len(taskRows))
	tasks := make([]catalogPodTaskResponse, 0, len(taskRows))
	for _, row := range taskRows {
		taskIDs = append(taskIDs, row.ID)
		tasks = append(tasks, catalogPodTaskResponse{
			ID:        row.ID,
			Title:     row.Title,
			Content:   row.Content,
			Questions: []catalogPodQuestionResponse{},
		})
	}

	if len(taskIDs) > 0 {
		tasksByID := make(map[uuid.UUID]*catalogPodTaskResponse, len(tasks))
		for i := range tasks {
			tasksByID[tasks[i].ID] = &tasks[i]
		}

		questions, err := q.ListPublishedPodQuestionsByTaskIDs(ctx, taskIDs)
		if err != nil {
			return catalogPodDetailResponse{}, err
		}
		for _, row := range questions {
			task, ok := tasksByID[row.TaskID]
			if !ok {
				continue
			}
			task.Questions = append(task.Questions, catalogQuestionFromRow(row))
		}
	}

	return catalogPodDetailResponse{
		TemplatesUnavailable: unavailable[base.ID],
		ID:                   base.ID,
		Title:                base.Title,
		Slug:                 base.Slug,
		Description:          base.Description,
		Image:                base.ImageURL,
		Creators:             nonNilPrincipals(creatorResponses),
		CreatedAt:            base.CreatedAt,
		CloneCount:           base.CloneCount,
		Tasks:                tasks,
	}, nil
}

func (h *PodsHandler) hydratePublishedPods(
	ctx context.Context,
	q *database.Queries,
	bases []publishedPodBase,
) ([]publishedPodResponse, error) {
	if len(bases) == 0 {
		return []publishedPodResponse{}, nil
	}

	podIDs := make([]uuid.UUID, 0, len(bases))
	for _, pod := range bases {
		podIDs = append(podIDs, pod.ID)
	}

	unavailable, templates, err := h.publishedTemplates(ctx, q, podIDs)
	if err != nil {
		return nil, err
	}
	creators, err := q.ListPublishedPodCreatorsByPodIDs(ctx, podIDs)
	if err != nil {
		return nil, err
	}
	audience, err := q.ListPublishedPodAudienceByPodIDs(ctx, podIDs)
	if err != nil {
		return nil, err
	}
	vms, err := q.ListPublishedPodVMsByPodIDs(ctx, podIDs)
	if err != nil {
		return nil, err
	}
	taskRows, err := q.ListPublishedPodTasksByPodIDs(ctx, podIDs)
	if err != nil {
		return nil, err
	}

	creatorsByPod := make(map[uuid.UUID][]publishedPodPrincipalResponse, len(bases))
	for _, row := range creators {
		creatorsByPod[row.PodID] = append(creatorsByPod[row.PodID], publishedPrincipalFromCreator(row))
	}
	audienceByPod := make(map[uuid.UUID][]publishedPodPrincipalResponse, len(bases))
	for _, row := range audience {
		audienceByPod[row.PodID] = append(audienceByPod[row.PodID], publishedPrincipalFromAudience(row))
	}
	vmsByPod := make(map[uuid.UUID][]publishedPodVMResponse, len(bases))
	for _, row := range vms {
		templateID := row.SourceInventoryItemID
		if row.IsRouter {
			templateID = h.RouterTemplateItemID
		}
		vmsByPod[row.PodID] = append(vmsByPod[row.PodID], publishedVMFromRow(row, templates[templateID]))
	}

	taskIDs := make([]uuid.UUID, 0, len(taskRows))
	tasksByPod := make(map[uuid.UUID][]*publishedPodTaskResponse, len(bases))
	tasksByID := make(map[uuid.UUID]*publishedPodTaskResponse, len(taskRows))
	for _, row := range taskRows {
		task := &publishedPodTaskResponse{
			ID:        row.ID,
			Title:     row.Title,
			Content:   row.Content,
			Questions: []publishedPodQuestionResponse{},
		}
		taskIDs = append(taskIDs, row.ID)
		tasksByID[row.ID] = task
		tasksByPod[row.PodID] = append(tasksByPod[row.PodID], task)
	}
	if len(taskIDs) > 0 {
		questions, err := q.ListPublishedPodQuestionsByTaskIDs(ctx, taskIDs)
		if err != nil {
			return nil, err
		}
		for _, row := range questions {
			task, ok := tasksByID[row.TaskID]
			if !ok {
				continue
			}
			task.Questions = append(task.Questions, publishedQuestionFromRow(row))
		}
	}

	response := make([]publishedPodResponse, 0, len(bases))
	for _, base := range bases {
		taskResponses := make([]publishedPodTaskResponse, 0, len(tasksByPod[base.ID]))
		for _, task := range tasksByPod[base.ID] {
			taskResponses = append(taskResponses, *task)
		}

		response = append(response, publishedPodResponse{
			TemplatesUnavailable: unavailable[base.ID],
			ID:                   base.ID,
			Title:                base.Title,
			Slug:                 base.Slug,
			Description:          base.Description,
			Image:                base.ImageURL,
			Creators:             nonNilPrincipals(creatorsByPod[base.ID]),
			CreatedAt:            base.CreatedAt,
			CloneCount:           base.CloneCount,
			Status:               string(base.Status),
			Audience:             nonNilPrincipals(audienceByPod[base.ID]),
			Tasks:                taskResponses,
			SourceFolder:         base.SourceFolderID,
			NetworkProfile:       base.NetworkProfileKey,
			CloneTargetKey:       base.CloneTargetKey,
			VirtualMachines:      nonNilVMs(vmsByPod[base.ID]),
		})
	}

	return response, nil
}
