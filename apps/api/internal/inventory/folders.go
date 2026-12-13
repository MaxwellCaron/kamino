package inventory

import (
	"context"
	"fmt"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/names"
	"github.com/google/uuid"
)

const (
	PurposePodsFolderDescription                 = "Manager-created pod workspaces. Create pods from the Pods area; publish a finished pod to make it available in the catalog."
	PurposePersonalPodsFolderDescription         = "Users create their personal lab from the Pods area. Kamino provisions its router and network."
	PurposeTemplatesFolderDescription            = "Source templates used when creating pods. Add Proxmox templates here so managers can include them in new pod workspaces."
	PurposePodVirtualMachinesFolderDescription   = "Working VMs for this pod. Build and test the pod here, then publish it when the workload is ready for others to clone."
	PurposePublishedPodTemplateFolderDescription = "Prepared template copies for this published pod. Kamino maintains these clones for catalog launches and reclones."
)

func (s *Service) EnsureFolderHasNoPodOperation(ctx context.Context, id uuid.UUID) error {
	item, err := s.Resources.Resolve(ctx, id)
	if err != nil {
		return err
	}
	busy, err := database.New(s.db).FolderContainsPodOperation(ctx, database.FolderContainsPodOperationParams{FolderID: &id, PoolPath: item.PoolID})
	if err != nil {
		return err
	}
	if busy {
		return fmt.Errorf("%w: this folder contains an unfinished pod operation", ErrInventoryItemInUse)
	}
	return nil
}

func (s *Service) CreateFolder(ctx context.Context, parentID uuid.UUID, name string) (uuid.UUID, error) {
	name = names.Normalize(name)
	if err := names.ValidateFolder(name); err != nil {
		return uuid.Nil, err
	}

	return s.Resources.CreatePool(ctx, parentID, name, nil)
}

func (s *Service) SetFolderDescription(ctx context.Context, id uuid.UUID, description string) error {
	normalizedDescription, err := NormalizeFolderDescription(&description)
	if err != nil {
		return err
	}

	comment := ""
	if normalizedDescription != nil {
		comment = *normalizedDescription
	}
	return s.Resources.UpdatePoolDescription(ctx, id, comment)
}
