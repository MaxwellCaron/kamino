package proxmox

import (
	"context"
	"fmt"
)

// SyncVMPoolMembership places a newly provisioned guest in its folder's bound pool.
func (c *Client) SyncVMPoolMembership(ctx context.Context, node string, vmid int, desiredPool string) error {
	if desiredPool == "" {
		return nil
	}
	guests, err := c.GetVMs(ctx)
	if err != nil {
		return err
	}
	for _, guest := range guests {
		if guest.VMID != vmid || guest.Node != node {
			continue
		}
		if guest.Pool == desiredPool {
			return nil
		}
		// Proxmox performs the membership transfer under its pool configuration lock.
		return c.put(ctx, "/api2/json/pools/", map[string]string{"poolid": desiredPool, "vms": fmt.Sprint(vmid), "allow-move": "1"}, nil)
	}
	return fmt.Errorf("could not confirm VM %d on %s before assigning pool %q", vmid, node, desiredPool)
}
