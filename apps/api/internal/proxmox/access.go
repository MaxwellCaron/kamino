package proxmox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var ErrInvalidCredentials = errors.New("invalid credentials")

type TicketAuthResult struct {
	UserID   string
	Ticket   string
	CSRF     string
	NeedTFA  bool
	IssuedAt time.Time
}

type AccessUser struct {
	UserID    string `json:"userid"`
	Comment   string `json:"comment"`
	Email     string `json:"email"`
	Enable    int    `json:"enable"`
	Expire    int    `json:"expire"`
	FirstName string `json:"firstname"`
	LastName  string `json:"lastname"`
	Groups    string `json:"groups"`
}

func (u *AccessUser) UnmarshalJSON(data []byte) error {
	type rawUser AccessUser
	raw := rawUser{Enable: 1}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*u = AccessUser(raw)
	return nil
}

type AccessGroup struct {
	GroupID string `json:"groupid"`
	Comment string `json:"comment"`
	Users   string `json:"users"`
}

type ticketAuthResponse struct {
	Username string `json:"username"`
	Ticket   string `json:"ticket"`
	CSRF     string `json:"CSRFPreventionToken"`
	NeedTFA  int    `json:"NeedTFA"`
}

func normalizeProxmoxUserID(username, defaultRealm string) string {
	username = strings.TrimSpace(username)
	defaultRealm = strings.TrimSpace(defaultRealm)
	if username == "" {
		return ""
	}
	if strings.Contains(username, "@") {
		return username
	}
	if defaultRealm == "" {
		return username
	}
	return username + "@" + defaultRealm
}

func ParseAccessGroups(raw string) []string {
	return parseAccessCSV(raw)
}

func ParseAccessUsers(raw string) []string {
	return parseAccessCSV(raw)
}

func parseAccessCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	values := make([]string, 0)
	for _, value := range strings.Split(raw, ",") {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		values = append(values, value)
	}
	return values
}

// AuthenticateTicket verifies credentials through Proxmox /access/ticket.
func (c *Client) AuthenticateTicket(
	ctx context.Context,
	username, password, defaultRealm string,
) (TicketAuthResult, error) {
	return c.ExchangeTicket(ctx, username, password, defaultRealm, "")
}

func (c *Client) ExchangeTicket(ctx context.Context, username, password, defaultRealm, challenge string) (TicketAuthResult, error) {
	userid := normalizeProxmoxUserID(username, defaultRealm)
	if userid == "" {
		return TicketAuthResult{}, ErrInvalidCredentials
	}

	form := url.Values{}
	form.Set("username", userid)
	form.Set("new-format", "1")
	form.Set("password", password)
	if challenge != "" {
		form.Set("tfa-challenge", challenge)
	}

	req, err := c.newRequest(ctx, http.MethodPost, "/api2/json/access/ticket", form)
	if err != nil {
		return TicketAuthResult{}, fmt.Errorf("authenticate ticket: %w", err)
	}
	var resp apiResponse[ticketAuthResponse]
	if err := c.do(req, &resp); err != nil {
		var statusErr *apiStatusError
		if errors.As(err, &statusErr) {
			if statusErr.statusCode == http.StatusUnauthorized || statusErr.statusCode == http.StatusForbidden {
				return TicketAuthResult{}, ErrInvalidCredentials
			}
			return TicketAuthResult{}, fmt.Errorf("Proxmox ticket exchange returned HTTP %d", statusErr.statusCode)
		}
		return TicketAuthResult{}, fmt.Errorf("authenticate ticket: %w", err)
	}

	data := resp.Data
	if data.Username == "" || data.Ticket == "" || (data.NeedTFA == 0 && (data.CSRF == "" || strings.Contains(data.Ticket, ":!tfa!"))) {
		return TicketAuthResult{}, errors.New("incomplete Proxmox ticket response")
	}
	return TicketAuthResult{UserID: data.Username, Ticket: data.Ticket, CSRF: data.CSRF, NeedTFA: data.NeedTFA != 0, IssuedAt: time.Now().UTC()}, nil
}

func (c *Client) ListAccessUsers(ctx context.Context) ([]AccessUser, error) {
	var resp apiResponse[[]AccessUser]
	if err := c.get(ctx, "/api2/json/access/users?full=1", &resp); err != nil {
		return nil, fmt.Errorf("list access users: %w", err)
	}
	if resp.Data == nil {
		return nil, fmt.Errorf("missing Proxmox users listing")
	}
	return resp.Data, nil
}

func (c *Client) ListAccessGroups(ctx context.Context) ([]AccessGroup, error) {
	var resp apiResponse[[]AccessGroup]
	if err := c.get(ctx, "/api2/json/access/groups", &resp); err != nil {
		return nil, fmt.Errorf("list access groups: %w", err)
	}
	if resp.Data == nil {
		return nil, fmt.Errorf("missing Proxmox groups listing")
	}
	return resp.Data, nil
}
