package requests

import (
	"context"
	"errors"
	"strings"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/MaxwellCaron/kamino/internal/vmactions"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (s *Service) executeApprovedRequest(
	ctx context.Context,
	requestRow database.GetRequestForExecutionRow,
) error {
	if s.px == nil || s.inventory == nil || s.authz == nil {
		return ErrRequestServiceUnavailable
	}
	if s.actions == nil {
		return ErrRequestServiceUnavailable
	}
	if requestRow.Kind == RequestKindPersonalPodCreate {
		if s.personalPods == nil || !s.personalPods.PersonalPodsEnabled() {
			return ErrRequestServiceUnavailable
		}
		_, err := s.personalPods.ProvisionPersonalPod(ctx, requestRow.RequesterPrincipalID)
		return err
	}
	if requestRow.InventoryItemID == nil {
		return ErrRequestMissingPayload
	}

	itemID := *requestRow.InventoryItemID
	required, err := requiredPermissionForRequestKind(requestRow.Kind)
	if err != nil {
		return err
	}

	perms, err := s.authz.EffectivePermissions(ctx, requestRow.RequesterPrincipalID, itemID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrRequestStale
		}
		return err
	}
	if !perms.Has(required) && !perms.CanRequest(required) {
		return ErrRequestStale
	}

	target, err := s.resolveVMTarget(ctx, itemID)
	if err != nil {
		return err
	}

	switch requestRow.Kind {
	case RequestKindInventoryVMPower:
		if !requestRow.PowerAction.Valid {
			return ErrRequestMissingPayload
		}
		return s.actions.PowerAction(ctx, target, powerActionForRequest(requestRow.PowerAction.InventoryRequestPowerAction))
	case RequestKindInventoryVMSnapshotCreate:
		if requestRow.SnapshotName == nil || strings.TrimSpace(*requestRow.SnapshotName) == "" {
			return ErrRequestMissingPayload
		}
		return s.executeCreateSnapshot(ctx, target, *requestRow.SnapshotName)
	case RequestKindInventoryVMSnapshotRollback:
		if requestRow.SnapshotName == nil || strings.TrimSpace(*requestRow.SnapshotName) == "" {
			return ErrRequestMissingPayload
		}
		return s.executeRollbackSnapshot(ctx, target, *requestRow.SnapshotName)
	default:
		return ErrRequestUnsupportedKind
	}
}

func (s *Service) resolveVMTarget(ctx context.Context, itemID uuid.UUID) (vmactions.Target, error) {
	record, err := s.authz.GetVMRecord(ctx, itemID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return vmactions.Target{}, ErrRequestStale
		}
		return vmactions.Target{}, err
	}

	_, err = proxmox.VerifyVMIdentity(ctx, s.px, proxmox.GuestType(record.GuestType), record.Node, int(record.Vmid), record.UpstreamUUID)
	if err != nil {
		switch {
		case errors.Is(err, proxmox.ErrVMIdentityNotConfigured),
			errors.Is(err, proxmox.ErrVMIdentityInvalid),
			errors.Is(err, proxmox.ErrVMIdentityMismatch):
			return vmactions.Target{}, ErrRequestStale
		default:
			return vmactions.Target{}, err
		}
	}

	return vmactions.Target{
		ItemID:    record.InventoryItemID,
		Node:      record.Node,
		VMID:      int(record.Vmid),
		GuestType: proxmox.GuestType(record.GuestType),
	}, nil
}

func (s *Service) executeCreateSnapshot(
	ctx context.Context,
	target vmactions.Target,
	snapshotName string,
) error {
	return s.actions.CreateSnapshot(
		ctx,
		target,
		strings.TrimSpace(snapshotName),
		"",
		false,
	)
}

func (s *Service) executeRollbackSnapshot(
	ctx context.Context,
	target vmactions.Target,
	snapshotName string,
) error {
	snapshotName = strings.TrimSpace(snapshotName)
	snapshots, err := s.px.GetSnapshots(ctx, target.GuestType, target.Node, target.VMID)
	if err != nil {
		return err
	}

	found := false
	for _, snapshot := range snapshots {
		if snapshot.Name == snapshotName {
			found = true
			break
		}
	}
	if !found {
		return ErrRequestStale
	}

	return s.actions.RollbackSnapshot(ctx, target, snapshotName)
}
