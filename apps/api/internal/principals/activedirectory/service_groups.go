package activedirectory

import (
	"context"
	"errors"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/principals"
	"github.com/google/uuid"
)

func (s *Service) ListGroups(ctx context.Context) ([]database.GetAllGroupsRow, error) {
	providerID, err := s.getProviderID(ctx)
	if err != nil {
		return nil, err
	}
	return database.New(s.db).GetAllGroups(ctx, providerID)
}

func (s *Service) CreateGroup(ctx context.Context, name, description string) (uuid.UUID, error) {
	if err := ValidateADCreateName(name); err != nil {
		return uuid.Nil, err
	}

	createdGroup, err := s.client.CreateGroup(ctx, name, description)
	if err != nil {
		return uuid.Nil, err
	}

	return s.upsertCreatedPrincipal(
		ctx,
		database.PrincipalTypeGroup,
		createdGroup.SID,
		createdGroup.Name,
		createdGroup.Description,
		createdGroup.CreatedAt,
	)
}

func (s *Service) UpdateGroup(ctx context.Context, id uuid.UUID, name, description string) error {
	q := database.New(s.db)
	p, err := q.GetPrincipalByID(ctx, id)
	if err != nil {
		return err
	}

	dn, err := s.lookupDN(ctx, p.ExternalID, "group")
	if err != nil {
		return err
	}

	if err := s.client.UpdateGroup(ctx, dn, name, description); err != nil {
		return err
	}

	observed, err := s.client.FetchGroupByDN(ctx, dn)
	if err != nil {
		return err
	}
	if observed == nil || observed.SID != p.ExternalID {
		return principals.ErrPrincipalNotFound
	}
	return principals.UpdateProfile(ctx, q, id, observed.Name, "", observed.Description)
}

func (s *Service) DeleteGroup(ctx context.Context, id uuid.UUID) error {
	q := database.New(s.db)
	p, err := q.GetPrincipalByID(ctx, id)
	if err != nil {
		return err
	}
	if p.PrincipalType != database.PrincipalTypeGroup {
		return principals.ErrUnsupportedPrincipal
	}
	if err := principals.EnsurePrincipalDeletable(ctx, q, id); err != nil {
		return err
	}

	dn, err := s.lookupDN(ctx, p.ExternalID, "group")
	if err != nil {
		if errors.Is(err, principals.ErrPrincipalNotFound) {
			return q.RetirePrincipal(ctx, id)
		}
		return err
	}

	if err := s.client.DeleteGroup(ctx, dn); err != nil {
		return err
	}

	return q.RetirePrincipal(ctx, id)
}
