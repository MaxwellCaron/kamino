package principals

import (
	"errors"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/google/uuid"
)

var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrPrincipalNotFound  = errors.New("principal not found")
)

type Membership struct {
	PrincipalIDs []uuid.UUID
	GroupCount   int
}

// Entry contains live directory attributes and the ID used by Kamino-owned records.
type Entry struct {
	ID            uuid.UUID              `json:"id"`
	PrincipalType database.PrincipalType `json:"principal_type"`
	ExternalID    string                 `json:"external_id"`
	Name          string                 `json:"name"`
	FullName      *string                `json:"full_name"`
	Description   *string                `json:"description"`
	MemberCount   *int                   `json:"member_count,omitempty"`
	Status        *bool                  `json:"status,omitempty"`
}
