package pods

import (
	"strings"
	"unicode"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/handlers/httpx"
	"github.com/MaxwellCaron/kamino/internal/principals"
	"github.com/MaxwellCaron/kamino/internal/proxmoxinventory"
	"github.com/google/uuid"
)

func publishedVMFromRow(row database.ListPublishedPodVMsByPodIDsRow, template proxmoxinventory.Item) publishedPodVMResponse {
	vm := publishedPodVMResponse{
		ID:   row.SourceInventoryItemID,
		Name: row.Name,

		IsRouter:   row.IsRouter,
		SegmentKey: row.SegmentKey,
		HostOctet:  row.HostOctet,

		RoleID: row.RoleID,
	}
	if template.Guest != nil && template.Guest.IsTemplate() {
		vm.CPUCount = template.CpuCount
		if template.MemoryMb != nil && *template.MemoryMb > 0 {
			vm.MemoryGB = new(memoryMBToGB(template.MemoryMb))
		}
		if template.DiskGb != nil && *template.DiskGb > 0 {
			vm.StorageGB = new(diskGBToInt(template.DiskGb))
		}
	}
	return vm
}

func publishedQuestionFromRow(row database.ListPublishedPodQuestionsByTaskIDsRow) publishedPodQuestionResponse {
	return publishedPodQuestionResponse{
		ID:            row.ID,
		Title:         row.Title,
		AnswerOutline: row.AnswerOutline,
		Description:   row.Description,
		Hint:          row.Hint,
	}
}

// maskAnswerOutline replaces every Unicode letter or number with '*', preserving whitespace and punctuation.
func maskAnswerOutline(outline string) string {
	var builder strings.Builder
	for _, r := range outline {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			builder.WriteRune('*')
			continue
		}
		builder.WriteRune(r)
	}
	return builder.String()
}

func catalogQuestionFromRow(row database.ListPublishedPodQuestionsByTaskIDsRow) catalogPodQuestionResponse {
	return catalogPodQuestionResponse{
		ID:          row.ID,
		Title:       row.Title,
		AnswerMask:  maskAnswerOutline(row.AnswerOutline),
		Description: row.Description,
		Hint:        row.Hint,
	}
}

func publishedPrincipalFromCreator(row database.ListPublishedPodCreatorsByPodIDsRow) publishedPodPrincipalResponse {
	return publishedPrincipal(row.ID, row.PrincipalType, row.ExternalID, row.Name, row.FullName, row.Description)
}

func publishedPrincipalFromAudience(row database.ListPublishedPodAudienceByPodIDsRow) publishedPodPrincipalResponse {
	return publishedPrincipal(row.ID, row.PrincipalType, row.ExternalID, row.Name, row.FullName, row.Description)
}

func publishedPrincipal(
	id uuid.UUID,
	principalType database.PrincipalType,
	externalID string,
	name *string,
	fullName *string,
	description *string,
) publishedPodPrincipalResponse {
	label := principals.FormatReference(name, fullName, externalID)
	descriptionValue := externalID
	if description != nil && strings.TrimSpace(*description) != "" {
		descriptionValue = *description
	}

	return publishedPodPrincipalResponse{
		ID:          id,
		Type:        string(principalType),
		Label:       label,
		Description: descriptionValue,
	}
}

func listPublishedRowsToBase(rows []database.ListPublishedPodsRow) []publishedPodBase {
	bases := make([]publishedPodBase, 0, len(rows))
	for _, row := range rows {
		bases = append(bases, publishedPodBase{
			ID:                row.ID,
			Title:             row.Title,
			Slug:              row.Slug,
			Description:       row.Description,
			ImageURL:          row.ImageUrl,
			Status:            row.Status,
			SourceFolderID:    row.SourceFolderID,
			NetworkProfileKey: row.NetworkProfileKey,
			CloneTargetKey:    row.CloneTargetKey,
			CloneCount:        row.CloneCount,
			CreatedAt:         httpx.OptionalTime(row.CreatedAt),
		})
	}
	return bases
}

func visiblePublishedRowsToBase(rows []database.ListVisiblePublishedPodsForPrincipalRow) []publishedPodBase {
	bases := make([]publishedPodBase, 0, len(rows))
	for _, row := range rows {
		bases = append(bases, publishedPodBase{
			ID:                row.ID,
			Title:             row.Title,
			Slug:              row.Slug,
			Description:       row.Description,
			ImageURL:          row.ImageUrl,
			Status:            row.Status,
			SourceFolderID:    row.SourceFolderID,
			NetworkProfileKey: row.NetworkProfileKey,
			CloneTargetKey:    row.CloneTargetKey,
			CloneCount:        row.CloneCount,
			CreatedAt:         httpx.OptionalTime(row.CreatedAt),
		})
	}
	return bases
}

func publishedRowToBase(row database.GetPublishedPodByIDRow) publishedPodBase {
	return publishedPodBase{
		ID:                row.ID,
		Title:             row.Title,
		Slug:              row.Slug,
		Description:       row.Description,
		ImageURL:          row.ImageUrl,
		Status:            row.Status,
		SourceFolderID:    row.SourceFolderID,
		NetworkProfileKey: row.NetworkProfileKey,
		CloneTargetKey:    row.CloneTargetKey,
		CloneCount:        row.CloneCount,
		CreatedAt:         httpx.OptionalTime(row.CreatedAt),
	}
}

func visiblePublishedSlugRowToBase(row database.GetVisiblePublishedPodBySlugRow) publishedPodBase {
	return publishedPodBase{
		ID:                row.ID,
		Title:             row.Title,
		Slug:              row.Slug,
		Description:       row.Description,
		ImageURL:          row.ImageUrl,
		Status:            row.Status,
		SourceFolderID:    row.SourceFolderID,
		NetworkProfileKey: row.NetworkProfileKey,
		CloneTargetKey:    row.CloneTargetKey,
		CloneCount:        row.CloneCount,
		CreatedAt:         httpx.OptionalTime(row.CreatedAt),
	}
}

func nonNilPrincipals(values []publishedPodPrincipalResponse) []publishedPodPrincipalResponse {
	if values == nil {
		return []publishedPodPrincipalResponse{}
	}
	return values
}

func nonNilVMs(values []publishedPodVMResponse) []publishedPodVMResponse {
	if values == nil {
		return []publishedPodVMResponse{}
	}
	return values
}
