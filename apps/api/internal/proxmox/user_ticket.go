package proxmox

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"
)

const TicketLifetime = 2 * time.Hour

type serviceCredentialsKey struct{}

// WithServiceCredentials authorizes a server-owned background operation to use the configured API token.
func WithServiceCredentials(ctx context.Context) context.Context {
	return context.WithValue(ctx, serviceCredentialsKey{}, true)
}

var ErrCredentialsRequired = errors.New("Proxmox credentials are required")

type userTicketKey struct{}
type userCredential struct {
	sessionID string
	ticket    TicketAuthResult
}

func WithUserTicket(ctx context.Context, sessionID string, ticket TicketAuthResult) context.Context {
	return context.WithValue(ctx, userTicketKey{}, userCredential{sessionID, ticket})
}

func SessionCacheKey(ctx context.Context) string {
	cred, _ := ctx.Value(userTicketKey{}).(userCredential)
	return cred.sessionID
}

func (c *Client) SetAuthHeaders(ctx context.Context, method string, headers http.Header) error {
	headers.Del("Authorization")
	headers.Del("Cookie")
	headers.Del("CSRFPreventionToken")
	cred, interactive := ctx.Value(userTicketKey{}).(userCredential)
	if !interactive {
		authorized, _ := ctx.Value(serviceCredentialsKey{}).(bool)
		if !authorized || c.tokenID == "" || c.secret == "" {
			return ErrCredentialsRequired
		}

		headers.Set("Authorization", fmt.Sprintf("PVEAPIToken=%s=%s", c.tokenID, c.secret))
		return nil
	}
	t := cred.ticket
	if t.NeedTFA || t.CSRF == "" || t.Ticket == "" || time.Since(t.IssuedAt) >= TicketLifetime {
		return ErrInvalidCredentials
	}
	headers.Set("Cookie", (&http.Cookie{Name: "PVEAuthCookie", Value: t.Ticket}).String())
	if method != http.MethodGet && method != http.MethodHead {
		headers.Set("CSRFPreventionToken", t.CSRF)
	}
	return nil
}
