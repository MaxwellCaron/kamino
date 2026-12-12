package proxmox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
)

func (c *Client) GetPools(ctx context.Context) ([]Pool, error) {
	var resp apiResponse[[]Pool]
	if err := c.get(ctx, "/api2/json/pools", &resp); err != nil {
		return nil, fmt.Errorf("fetching pools: %w", err)
	}
	return resp.Data, nil
}

func (c *Client) GetVMs(ctx context.Context) ([]VM, error) {
	vms, err := c.listClusterVMs(ctx)
	if err != nil {
		return nil, err
	}
	return c.filterVMs(vms), nil
}

// A guest moved outside Kamino's configured nodes must still protect its original binding.
func (c *Client) ClusterHasVMID(ctx context.Context, vmid int) (bool, error) {
	// Cluster resource lists are permission-filtered. The allocator checks the VMID
	// against the cluster-wide namespace even when a guest is outside our scope.
	available, err := c.IsVMIDAvailable(ctx, vmid)
	return !available, err
}

func (c *Client) listClusterVMs(ctx context.Context) ([]VM, error) {
	var resp apiResponse[[]VM]
	if err := c.get(ctx, "/api2/json/cluster/resources?type=vm", &resp); err != nil {
		return nil, fmt.Errorf("fetching VMs: %w", err)
	}
	return resp.Data, nil
}

func (c *Client) GetVMRuntimeStatus(ctx context.Context, gt GuestType, node string, vmid int) (string, error) {
	if err := c.requireAllowedNode(node); err != nil {
		return "", err
	}

	path := guestPath(gt, node, vmid, "/status/current")
	var resp apiResponse[map[string]any]
	if err := c.get(ctx, path, &resp); err != nil {
		return "", fmt.Errorf("fetching VM runtime status: %w", err)
	}

	status := strings.ToLower(strings.TrimSpace(getStringValue(resp.Data["status"])))
	if status == "" {
		return "", fmt.Errorf("VM %d runtime status response did not include status", vmid)
	}
	return status, nil
}

// WaitForVMRuntimeStatus polls the node-local runtime status until it matches.
func (c *Client) WaitForVMRuntimeStatus(ctx context.Context, gt GuestType, node string, vmid int, expected string, timeout time.Duration) error {
	if err := c.requireAllowedNode(node); err != nil {
		return err
	}
	expected = strings.ToLower(strings.TrimSpace(expected))
	if expected == "" {
		return fmt.Errorf("expected status is required")
	}
	if timeout <= 0 {
		return fmt.Errorf("timeout must be positive")
	}

	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	lastStatus := ""
	for {
		status, err := c.GetVMRuntimeStatus(waitCtx, gt, node, vmid)
		if err != nil {
			return err
		}
		lastStatus = status
		if status == expected {
			return nil
		}

		select {
		case <-waitCtx.Done():
			if lastStatus == "" {
				return fmt.Errorf("waiting for VM %d to reach %s: %w", vmid, expected, waitCtx.Err())
			}
			return fmt.Errorf("waiting for VM %d to reach %s: last status %q: %w", vmid, expected, lastStatus, waitCtx.Err())
		case <-ticker.C:
		}
	}
}

func (c *Client) GetVMConfig(ctx context.Context, gt GuestType, node string, vmid int) (map[string]any, error) {
	if err := c.requireAllowedNode(node); err != nil {
		return nil, err
	}

	path := guestPath(gt, node, vmid, "/config")
	var resp apiResponse[map[string]any]
	if err := c.get(ctx, path, &resp); err != nil {
		return nil, fmt.Errorf("fetching VM config: %w", err)
	}

	return resp.Data, nil
}

// IsMissingGuestConfig recognizes PVE's missing config file response only for the requested guest.
func IsMissingGuestConfig(err error, gt GuestType, node string, vmid int) bool {
	var status *apiStatusError
	if !errors.As(err, &status) || status.cause != nil {
		return false
	}
	if status.statusCode == http.StatusNotFound {
		return true
	}
	if status.statusCode != http.StatusInternalServerError {
		return false
	}
	dir := "qemu-server"
	switch gt {
	case GuestQEMU:
	case GuestLXC:
		dir = "lxc"
	default:
		return false
	}
	expected := fmt.Sprintf("Configuration file 'nodes/%s/%s/%d.conf' does not exist", node, dir, vmid)
	detail := strings.TrimSpace(status.responseBody)
	var envelope struct {
		Message string `json:"message"`
	}
	if json.Unmarshal([]byte(detail), &envelope) == nil {
		detail = strings.TrimSpace(envelope.Message)
	}
	return detail == expected
}

func ConfigIdentity(gt GuestType, config map[string]any, vmid int) (uuid.UUID, error) {
	if gt == GuestLXC {
		id, _, err := containerIdentity(getStringValue(config["meta"]), vmid)
		return id, err
	}
	return parseVMUpstreamUUID(getStringValue(config["smbios1"]))
}

func (c *Client) GetVMIdentity(ctx context.Context, gt GuestType, node string, vmid int) (*VMIdentity, error) {
	data, err := c.GetVMConfig(ctx, gt, node, vmid)
	if err != nil {
		return nil, err
	}

	if gt == GuestLXC {
		summary, err := parseLXCConfigSummary(data, vmid)
		if err != nil {
			return nil, err
		}
		return &VMIdentity{
			Name:         summary.Name,
			IsTemplate:   summary.IsTemplate,
			UpstreamUUID: summary.UpstreamUUID,
		}, nil
	}

	identity, err := parseVMIdentity(data, vmid)
	if err != nil {
		return nil, err
	}

	return identity, nil
}

func (c *Client) GetVMConfigSummary(ctx context.Context, gt GuestType, node string, vmid int) (*VMConfigSummary, error) {
	data, err := c.GetVMConfig(ctx, gt, node, vmid)
	if err != nil {
		return nil, err
	}

	if gt == GuestLXC {
		return parseLXCConfigSummary(data, vmid)
	}

	return parseVMConfigSummary(data, vmid)
}

// EnsureVMUpstreamUUID returns the guest UUID, assigning SMBIOS UUID for qemu when missing.
func (c *Client) EnsureVMUpstreamUUID(ctx context.Context, gt GuestType, node string, vmid int) (uuid.UUID, error) {
	data, err := c.GetVMConfig(ctx, gt, node, vmid)
	if err != nil {
		return uuid.Nil, err
	}

	if gt == GuestLXC {
		id, _, err := containerIdentity(getStringValue(data["meta"]), vmid)
		return id, err
	}
	current, err := parseVMUpstreamUUID(getStringValue(data["smbios1"]))
	if err == nil {
		return current, nil
	}
	if !errors.Is(err, ErrVMIdentityNotConfigured) && !errors.Is(err, ErrVMIdentityInvalid) {
		return uuid.Nil, err
	}

	upstreamUUID := uuid.New()
	if err := c.SetVMUpstreamUUID(ctx, node, vmid, upstreamUUID); err != nil {
		return uuid.Nil, err
	}

	return upstreamUUID, nil
}

// GetEnsuredVMConfigSummary fetches the guest config once, repairing a missing/invalid QEMU UUID in place, with no second GET.
func (c *Client) GetEnsuredVMConfigSummary(ctx context.Context, gt GuestType, node string, vmid int) (*VMConfigSummary, error) {
	data, err := c.GetVMConfig(ctx, gt, node, vmid)
	if err != nil {
		return nil, err
	}

	if gt == GuestLXC {
		return parseLXCConfigSummary(data, vmid)
	}

	_, err = parseVMUpstreamUUID(getStringValue(data["smbios1"]))
	if err == nil {
		return parseVMConfigSummary(data, vmid)
	}
	if !errors.Is(err, ErrVMIdentityNotConfigured) && !errors.Is(err, ErrVMIdentityInvalid) {
		return nil, err
	}

	updatedSMBIOS := withVMUpstreamUUID(getStringValue(data["smbios1"]), uuid.New())
	if err := c.putVMUpstreamUUID(ctx, node, vmid, updatedSMBIOS); err != nil {
		return nil, err
	}
	data["smbios1"] = updatedSMBIOS

	return parseVMConfigSummary(data, vmid)
}

// SetVMUpstreamUUID updates the Proxmox config so the VM exposes the provided SMBIOS UUID.
func (c *Client) SetVMUpstreamUUID(ctx context.Context, node string, vmid int, upstreamUUID uuid.UUID) error {
	data, err := c.GetVMConfig(ctx, GuestQEMU, node, vmid)
	if err != nil {
		return err
	}

	return c.putVMUpstreamUUID(ctx, node, vmid, withVMUpstreamUUID(getStringValue(data["smbios1"]), upstreamUUID))
}

// putVMUpstreamUUID sends the already-computed smbios1 value; callers own fetching and merging it.
func (c *Client) putVMUpstreamUUID(ctx context.Context, node string, vmid int, smbios1 string) error {
	path := fmt.Sprintf("/api2/json/nodes/%s/qemu/%d/config", node, vmid)
	if err := c.put(ctx, path, map[string]string{"smbios1": smbios1}, nil); err != nil {
		return fmt.Errorf("setting VM upstream uuid: %w", err)
	}
	return nil
}
