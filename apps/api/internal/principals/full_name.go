package principals

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/google/uuid"
)

const MaxFullNameLength = 128

var ErrFullNameTooLong = errors.New("full name must be 128 characters or fewer")

func NormalizeFullName(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", nil
	}
	if utf8.RuneCountInString(trimmed) > MaxFullNameLength {
		return "", ErrFullNameTooLong
	}

	return trimmed, nil
}

func FormatReference(name, fullName *string, externalID string) string {
	base := externalID
	if name != nil {
		trimmedName := strings.TrimSpace(*name)
		if trimmedName != "" {
			base = trimmedName
		}
	}

	if fullName == nil {
		return base
	}

	trimmedFullName := strings.TrimSpace(*fullName)
	if trimmedFullName == "" {
		return base
	}
	if strings.EqualFold(trimmedFullName, base) {
		return base
	}

	return base + " (" + trimmedFullName + ")"
}

// UpdateProfile only writes to the linked generation. A concurrent retirement
// must never reattach these fields to a new principal with the same login.
func UpdateProfile(ctx context.Context, q *database.Queries, id uuid.UUID, name, fullName, description string) error {
	updated, err := q.UpdatePrincipalProfile(ctx, database.UpdatePrincipalProfileParams{ID: id, Name: &name, FullName: strings.TrimSpace(fullName), Description: description})
	if err == nil && updated == 0 {
		return ErrPrincipalNotFound
	}
	return err
}
