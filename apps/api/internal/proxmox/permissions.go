package proxmox

import (
	"context"
	"net/url"
)

// EffectivePermissions returns Proxmox's computed privileges. Values indicate propagation;
// a privilege with value zero still grants access at the requested path.
func (c *Client) EffectivePermissions(ctx context.Context, path string) (map[string]map[string]int, error) {
	endpoint := "/api2/json/access/permissions"
	if path != "" {
		endpoint += "?" + url.Values{"path": {path}}.Encode()
	}
	var response apiResponse[map[string]map[string]int]
	if err := c.get(ctx, endpoint, &response); err != nil {
		return nil, err
	}
	return response.Data, nil
}
