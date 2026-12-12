package auth

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"time"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/google/uuid"
)

func (s *Service) ticketCipher() (cipher.AEAD, error) {
	mac := hmac.New(sha256.New, s.secret)
	mac.Write([]byte("kamino/proxmox-session-ticket/v1"))
	block, err := aes.NewCipher(mac.Sum(nil))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func (s *Service) SealTicket(principal uuid.UUID, ticket proxmox.TicketAuthResult) ([]byte, error) {
	aead, err := s.ticketCipher()
	if err != nil {
		return nil, err
	}
	plain, err := json.Marshal(ticket)
	if err != nil {
		return nil, err
	}
	return aead.Seal(nil, nil, plain, principal[:]), nil
}

func (s *Service) OpenTicket(principal uuid.UUID, sealed []byte) (proxmox.TicketAuthResult, error) {
	var ticket proxmox.TicketAuthResult
	aead, err := s.ticketCipher()
	if err != nil {
		return ticket, err
	}
	if len(sealed) < aead.Overhead() {
		return ticket, ErrInvalidSession
	}
	plain, err := aead.Open(nil, nil, sealed, principal[:])
	if err != nil || json.Unmarshal(plain, &ticket) != nil || ticket.UserID == "" || ticket.Ticket == "" || ticket.CSRF == "" || ticket.NeedTFA || time.Since(ticket.IssuedAt) >= proxmox.TicketLifetime {
		return ticket, ErrInvalidSession
	}
	return ticket, nil
}

func (m *SessionManager) ActiveSessionTicket(ctx context.Context, id, principal uuid.UUID) ([]byte, error) {
	return database.New(m.store).GetActiveSessionTicket(ctx, database.GetActiveSessionTicketParams{ID: id, PrincipalID: principal})
}

// Renew only while Proxmox accepts the original authenticated ticket. Passwords are never stored.
func (m *SessionManager) RefreshTicket(ctx context.Context, auth *Service, px *proxmox.Client, session Session) (proxmox.TicketAuthResult, error) {
	ticket, err := auth.OpenTicket(session.PrincipalID, session.ProviderTicket)
	if err != nil || time.Since(ticket.IssuedAt) < time.Hour {
		return ticket, err
	}
	renewed, err := px.AuthenticateTicket(ctx, ticket.UserID, ticket.Ticket, "")
	if err != nil {
		if errors.Is(err, proxmox.ErrInvalidCredentials) {
			return ticket, ErrInvalidSession
		}
		return ticket, err
	}
	if renewed.NeedTFA || renewed.UserID != ticket.UserID {
		return ticket, ErrInvalidSession
	}
	sealed, err := auth.SealTicket(session.PrincipalID, renewed)
	if err != nil {
		return ticket, err
	}
	count, err := database.New(m.store).UpdateSessionTicket(ctx, database.UpdateSessionTicketParams{ID: session.ID, ProviderTicket: sealed})
	if err == nil && count != 1 {
		err = ErrInvalidSession
	}
	return renewed, err
}
