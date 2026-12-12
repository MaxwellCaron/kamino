package proxmoxprincipals

import (
	"context"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/principals"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Service struct {
	db     *pgxpool.Pool
	client *proxmox.Client
}

func NewService(db *pgxpool.Pool, client *proxmox.Client) *Service {
	return &Service{db: db, client: client}
}

func (s *Service) getProviderID(ctx context.Context) (uuid.UUID, error) {
	return database.New(s.db).GetPrincipalProviderByType(ctx, database.PrincipalProviderTypeProxmox)
}

func (s *Service) lookupAccessUser(ctx context.Context, userid string) (proxmox.AccessUser, error) {
	users, err := s.client.ListAccessUsers(ctx)
	if err != nil {
		return proxmox.AccessUser{}, err
	}
	for _, user := range users {
		if user.UserID == userid {
			return user, nil
		}
	}
	return proxmox.AccessUser{}, principals.ErrPrincipalNotFound
}
