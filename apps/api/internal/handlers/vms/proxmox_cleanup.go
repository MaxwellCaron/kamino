package vms

import (
	"context"
	"log"
	"time"

	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/google/uuid"
)

type proxmoxVMDeleter interface {
	proxmox.VMIdentityReader
	DeleteVM(ctx context.Context, gt proxmox.GuestType, node string, vmid int) error
}

func cleanupProxmoxVM(parent context.Context, px proxmoxVMDeleter, node string, vmid int, expected uuid.UUID, reason string) {
	if px == nil {
		return
	}

	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 30*time.Second)
	defer cancel()

	if _, err := proxmox.VerifyVMIdentity(ctx, px, proxmox.GuestQEMU, node, vmid, expected); err != nil {
		log.Printf("proxmox cleanup after %s: retaining VM %d on %s because its identity could not be verified: %v", reason, vmid, node, err)
		return
	}
	if err := px.DeleteVM(ctx, proxmox.GuestQEMU, node, vmid); err != nil {
		log.Printf("proxmox cleanup after %s: failed to delete VM %d on %s: %v", reason, vmid, node, err)
	}
}
