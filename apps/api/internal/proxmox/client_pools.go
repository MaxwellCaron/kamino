package proxmox

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

var ErrPoolNotEmpty = errors.New("the Proxmox pool must be empty before deletion")

var ErrPoolAlreadyExists = errors.New("this Proxmox pool already exists")

var ErrPoolLeafMustStartWithLetter = errors.New("pool leaf name must start with a letter")

// poolLeafStartsWithLetter reports whether the final path segment of a
// (possibly nested) pool ID starts with an ASCII letter — the only IDs
// PVE9 allows POST /pools to create. Existing PVE8-era IDs bypass this.
func poolLeafStartsWithLetter(poolID string) bool {
	leaf := poolID
	if i := strings.LastIndex(poolID, "/"); i >= 0 {
		leaf = poolID[i+1:]
	}
	if leaf == "" {
		return false
	}
	first := leaf[0]
	return (first >= 'A' && first <= 'Z') || (first >= 'a' && first <= 'z')
}

func (c *Client) CreatePool(ctx context.Context, poolID string, comment *string) error {
	if !poolLeafStartsWithLetter(poolID) {
		return fmt.Errorf("pool %q: %w", poolID, ErrPoolLeafMustStartWithLetter)
	}

	payload := map[string]string{
		"poolid": poolID,
	}
	if comment != nil {
		payload["comment"] = *comment
	}

	var resp apiResponse[any]
	err := c.post(ctx, "/api2/json/pools", payload, &resp)
	var status *apiStatusError
	if errors.As(err, &status) && strings.Contains(status.responseBody, "pool '"+poolID+"' already exists") {
		return ErrPoolAlreadyExists
	}
	return err
}

func (c *Client) DeletePool(ctx context.Context, poolID string) error {
	var resp apiResponse[any]
	err := c.delete(ctx, poolEndpoint(poolID), &resp)
	var status *apiStatusError
	if errors.As(err, &status) && strings.Contains(status.responseBody, "pool '"+poolID+"' is not empty") {
		return ErrPoolNotEmpty
	}
	return err
}

// DeletePools deletes the supplied, already-ordered pool IDs, stopping at the first failure; missing targets are skipped.
func (c *Client) DeletePools(ctx context.Context, poolIDs []string) error {
	for _, poolID := range poolIDs {
		err := c.DeletePool(ctx, poolID)
		if err == nil {
			continue
		}
		// A scoped list can omit an existing pool. Only skip an explicit provider observation of absence.
		var status *apiStatusError
		if errors.As(err, &status) && (status.statusCode == 404 || (status.statusCode == 500 && strings.Contains(status.responseBody, "pool '"+poolID+"' does not exist"))) {
			continue
		}
		return fmt.Errorf("deleting pool %q: %w", poolID, err)
	}

	return nil
}

func poolEndpoint(poolID string) string {
	query := url.Values{}
	query.Set("poolid", poolID)
	return "/api2/json/pools/?" + query.Encode()
}

func (c *Client) UpdatePoolComment(ctx context.Context, poolID, comment string) error {
	return c.put(ctx, "/api2/json/pools/", map[string]string{"poolid": poolID, "comment": comment}, nil)
}

func (c *Client) MovePoolMembers(ctx context.Context, poolID string, vmids []string, remove bool) error {
	data := map[string]string{"poolid": poolID, "vms": strings.Join(vmids, ",")}
	if remove {
		data["delete"] = "1"
	} else {
		data["allow-move"] = "1"
	}
	return c.put(ctx, "/api2/json/pools/", data, nil)
}

func (c *Client) CountPoolGuests(ctx context.Context, poolID string) (int32, error) {
	if poolID == "" {
		return 0, errors.New("a Proxmox pool is required for guest quotas")
	}
	var response apiResponse[[]struct {
		Members []struct {
			Type string `json:"type"`
		} `json:"members"`
	}]
	if err := c.get(ctx, poolEndpoint(poolID), &response); err != nil {
		return 0, err
	}
	if len(response.Data) != 1 {
		return 0, fmt.Errorf("missing details for pool %q", poolID)
	}
	var count int32
	for _, m := range response.Data[0].Members {
		if m.Type == "qemu" || m.Type == "lxc" {
			count++
		}
	}
	return count, nil
}
