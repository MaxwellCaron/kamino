package auth

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/MaxwellCaron/kamino/internal/auth"
	"github.com/MaxwellCaron/kamino/internal/authorization"
	"github.com/MaxwellCaron/kamino/internal/handlers/httpx"
	"github.com/MaxwellCaron/kamino/internal/principals"
	"github.com/MaxwellCaron/kamino/internal/principals/proxmoxprincipals"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"strings"
)

type AuthHandler struct {
	Auth         *auth.Service
	Sessions     *auth.SessionManager
	Directory    *proxmoxprincipals.Service
	PX           *proxmox.Client
	DefaultRealm string
	Authz        *authorization.Service

	CookieSecure bool
}

type loginRequest struct {
	Challenge string `json:"challenge"`
	Username  string `json:"username" binding:"required"`
	Password  string `json:"password" binding:"required"`
}

type authUser struct {
	ID                    any                                `json:"id"`
	GroupCount            int                                `json:"group_count"`
	Username              string                             `json:"username"`
	ManagementPermissions httpx.ManagementPermissionEnvelope `json:"management_permissions"`
}

type authResponse struct {
	User                 authUser  `json:"user"`
	AccessTokenExpiresAt time.Time `json:"access_token_expires_at"`
}

func (h *AuthHandler) Login(c *gin.Context) {
	var req loginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.WriteInvalidRequest(c, "username and password are required")
		return
	}

	ctx := c.Request.Context()
	ticket, err := h.PX.ExchangeTicket(ctx, req.Username, req.Password, h.DefaultRealm, req.Challenge)
	if err != nil {
		if errors.Is(err, proxmox.ErrInvalidCredentials) {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials"})
			return
		}
		httpx.WriteLoggedError(c, http.StatusBadGateway, "authentication service unavailable", "authenticate through Proxmox", err)
		return
	}
	c.Header("Cache-Control", "no-store")
	if ticket.NeedTFA {
		if !strings.HasPrefix(ticket.Ticket, "PVE:!tfa!") {
			c.JSON(http.StatusBadGateway, gin.H{"error": "unsupported Proxmox challenge"})
			return
		}
		c.JSON(http.StatusAccepted, gin.H{"username": ticket.UserID, "challenge": ticket.Ticket})
		return
	}
	ctx = proxmox.WithUserTicket(ctx, "", ticket)
	principal, err := h.Directory.ResolveSessionPrincipal(ctx, ticket.UserID)
	if err != nil {
		if errors.Is(err, principals.ErrInvalidCredentials) || errors.Is(err, principals.ErrPrincipalNotFound) {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "account unavailable"})
			return
		}
		httpx.WriteLoggedError(c, http.StatusBadGateway, "unable to read Proxmox account", "resolve signed-in user", err)
		return
	}
	sealed, err := h.Auth.SealTicket(principal, ticket)
	if err != nil {
		httpx.WriteLoggedError(c, http.StatusInternalServerError, "failed to create session", "encrypt provider ticket", err)
		return
	}
	refresh, session, err := h.Sessions.CreateSession(ctx, principal, c.GetHeader("User-Agent"), c.ClientIP(), sealed)
	if err != nil {
		httpx.WriteLoggedError(c, http.StatusInternalServerError, "failed to create session", "create auth session", err)
		return
	}
	h.issueSession(c, refresh, session, ticket)
}

func (h *AuthHandler) Refresh(c *gin.Context) {
	refreshToken, err := c.Cookie(auth.RefreshCookieName)
	if err != nil {
		httpx.ClearAccessCookie(c, h.CookieSecure)
		httpx.ClearRefreshCookie(c, h.CookieSecure)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "no refresh token"})
		return
	}

	newRefreshToken, session, err := h.Sessions.RefreshSession(
		c.Request.Context(),
		refreshToken,
		c.GetHeader("User-Agent"),
		c.ClientIP(),
	)
	if err != nil {
		if errors.Is(err, auth.ErrRefreshCollision) {
			c.Header("Retry-After", "1")
			httpx.WriteConflict(c, "refresh already completed; retry")
			return
		}
		httpx.ClearAccessCookie(c, h.CookieSecure)
		httpx.ClearRefreshCookie(c, h.CookieSecure)
		if errors.Is(err, auth.ErrInvalidSession) {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid refresh token"})
			return
		}
		httpx.WriteLoggedError(c, http.StatusInternalServerError, "authentication service unavailable", "refresh auth session", err)
		return
	}

	ticket, err := h.Sessions.RefreshTicket(c.Request.Context(), h.Auth, h.PX, session)
	if err == nil {
		ctx := proxmox.WithUserTicket(c.Request.Context(), session.ID.String(), ticket)
		var id uuid.UUID
		id, err = h.Directory.ResolveSessionPrincipal(ctx, ticket.UserID)
		if err == nil && id != session.PrincipalID {
			err = auth.ErrInvalidSession
		}
	}
	if err != nil {
		if errors.Is(err, auth.ErrInvalidSession) || errors.Is(err, principals.ErrInvalidCredentials) || errors.Is(err, principals.ErrPrincipalNotFound) {
			_ = h.Sessions.RevokeSession(c.Request.Context(), newRefreshToken)
			httpx.ClearAccessCookie(c, h.CookieSecure)
			httpx.ClearRefreshCookie(c, h.CookieSecure)
			c.JSON(http.StatusUnauthorized, gin.H{"error": "sign in again"})
			return
		}
		// The refresh token may already have rotated while Proxmox was unavailable.
		httpx.SetRefreshCookie(c, newRefreshToken, session.ExpiresAt, h.CookieSecure)
		httpx.WriteLoggedError(c, http.StatusBadGateway, "authentication service unavailable", "refresh Proxmox account", err)
		return
	}
	h.issueSession(c, newRefreshToken, session, ticket)
}

func (h *AuthHandler) issueSession(c *gin.Context, refresh string, session auth.Session, ticket proxmox.TicketAuthResult) {
	ctx := authorization.WithPrincipalCache(proxmox.WithUserTicket(c.Request.Context(), session.ID.String(), ticket))
	token, expires, err := h.Auth.GenerateAccessToken(session.PrincipalID, session.ID, ticket.UserID)
	if err != nil {
		_ = h.Sessions.RevokeSession(ctx, refresh)
		httpx.WriteLoggedError(c, http.StatusInternalServerError, "failed to create session", "sign access token", err)
		return
	}
	permissions, err := h.managementPermissions(ctx, session.PrincipalID)
	if err != nil {
		_ = h.Sessions.RevokeSession(ctx, refresh)
		httpx.WriteLoggedError(c, http.StatusInternalServerError, "failed to read management permissions", "session permissions", err)
		return
	}
	count, err := h.groupCount(ctx, session.PrincipalID)
	if err != nil {
		_ = h.Sessions.RevokeSession(ctx, refresh)
		httpx.WriteLoggedError(c, http.StatusInternalServerError, "failed to read account groups", "session memberships", err)
		return
	}
	httpx.SetAccessCookie(c, token, expires, h.CookieSecure)
	httpx.SetRefreshCookie(c, refresh, session.ExpiresAt, h.CookieSecure)
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, authResponse{User: authUser{ID: session.PrincipalID, Username: ticket.UserID, GroupCount: count, ManagementPermissions: permissions}, AccessTokenExpiresAt: expires})
}

func (h *AuthHandler) Logout(c *gin.Context) {
	if refreshToken, err := c.Cookie(auth.RefreshCookieName); err == nil {
		if revokeErr := h.Sessions.RevokeSession(c.Request.Context(), refreshToken); revokeErr != nil {
			httpx.LogRequestError(c, "revoke auth session on logout", revokeErr)
		}
	}

	httpx.ClearAccessCookie(c, h.CookieSecure)
	httpx.ClearRefreshCookie(c, h.CookieSecure)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *AuthHandler) Me(c *gin.Context) {
	userID, _ := c.Get("userID")
	username, _ := c.Get("username")
	accessTokenExpiresAt, _ := c.Get("accessTokenExpiresAt")

	expiresAt, _ := accessTokenExpiresAt.(time.Time)
	usernameStr, _ := username.(string)
	principalID, _ := userID.(uuid.UUID)

	managementPermissions, err := h.managementPermissions(c.Request.Context(), principalID)
	if err != nil {
		httpx.WriteLoggedError(c, http.StatusInternalServerError, "failed to load access rules", "load management permissions for current user", err)
		return
	}
	groupCount, err := h.groupCount(c.Request.Context(), principalID)
	if err != nil {
		httpx.WriteLoggedError(c, http.StatusInternalServerError, "failed to load group memberships", "load group count for current user", err)
		return
	}

	c.JSON(http.StatusOK, authResponse{
		User: authUser{
			ID:                    userID,
			GroupCount:            groupCount,
			Username:              usernameStr,
			ManagementPermissions: managementPermissions,
		},
		AccessTokenExpiresAt: expiresAt,
	})
}

func (h *AuthHandler) managementPermissions(
	ctx context.Context,
	principalID uuid.UUID,
) (httpx.ManagementPermissionEnvelope, error) {
	if h.Authz == nil || principalID == uuid.Nil {
		return httpx.ManagementPermissionEnvelope{}, nil
	}

	perms, err := h.Authz.EffectiveManagementPermissions(ctx, principalID)
	if err != nil {
		return httpx.ManagementPermissionEnvelope{}, err
	}

	return httpx.ToManagementPermissionEnvelope(perms), nil
}

func (h *AuthHandler) groupCount(
	ctx context.Context,
	principalID uuid.UUID,
) (int, error) {
	if principalID == uuid.Nil {
		return 0, nil
	}

	membership, err := h.Authz.Membership(ctx, principalID)
	return membership.GroupCount, err
}
