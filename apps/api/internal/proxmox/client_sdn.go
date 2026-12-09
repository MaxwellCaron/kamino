package proxmox

import (
	"context"
	"fmt"
	"strings"
	"time"
)

func (c *Client) GetVNets(ctx context.Context) ([]VNet, error) {
	return c.getVNets(ctx, "/api2/json/cluster/sdn/vnets?running=1")
}

func (c *Client) GetConfiguredVNets(ctx context.Context) ([]VNet, error) {
	return c.getVNets(ctx, "/api2/json/cluster/sdn/vnets")
}

func (c *Client) getVNets(ctx context.Context, path string) ([]VNet, error) {
	var resp apiResponse[[]VNet]
	if err := c.get(ctx, path, &resp); err != nil {
		return nil, fmt.Errorf("fetching VNets: %w", err)
	}
	return resp.Data, nil
}

func (c *Client) GetSDNZones(ctx context.Context) ([]SDNZone, error) {
	var resp apiResponse[[]SDNZone]
	if err := c.get(ctx, "/api2/json/cluster/sdn/zones", &resp); err != nil {
		return nil, fmt.Errorf("fetching SDN zones: %w", err)
	}
	return resp.Data, nil
}

func (c *Client) CreateVNet(ctx context.Context, params map[string]string) error {
	var resp apiResponse[any]
	return c.post(ctx, "/api2/json/cluster/sdn/vnets", params, &resp)
}

func (c *Client) UpdateVNet(ctx context.Context, vnet string, params map[string]string) error {
	path := fmt.Sprintf("/api2/json/cluster/sdn/vnets/%s", vnet)
	return c.put(ctx, path, params, nil)
}

func (c *Client) DeleteVNet(ctx context.Context, vnet string) error {
	path := fmt.Sprintf("/api2/json/cluster/sdn/vnets/%s", vnet)
	var resp apiResponse[any]
	return c.delete(ctx, path, &resp)
}

func (c *Client) ApplySDN(ctx context.Context) error {
	var resp apiResponse[string]
	if err := c.put(ctx, "/api2/json/cluster/sdn", nil, &resp); err != nil {
		return err
	}
	parts := strings.SplitN(resp.Data, ":", 3)
	if len(parts) != 3 || parts[0] != "UPID" || parts[1] == "" {
		return fmt.Errorf("%w: missing SDN reload task identifier", ErrOutcomeUnconfirmed)
	}
	wait, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	status, err := c.waitForTaskResult(wait, parts[1], resp.Data)
	if err != nil {
		return err
	}
	if status.ExitStatus != "OK" {
		return fmt.Errorf("%w: SDN reload finished with %s", ErrOutcomeUnconfirmed, status.ExitStatus)
	}
	return nil
}
