package pods

import (
	"fmt"
	"strings"
	"time"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/names"
	"github.com/MaxwellCaron/kamino/internal/principals"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgtype"
)

func currentUsername(c *gin.Context) (string, bool) {
	value, ok := c.Get("username")
	if !ok {
		return "", false
	}
	username, ok := value.(string)
	username = strings.TrimSpace(username)
	return username, ok && username != ""
}

func cloneOwnerFromPrincipal(row database.ListPrincipalDetailsByIDsRow) publishedPodCloneOwnerResponse {
	label := principals.FormatReference(row.Name, row.FullName, row.ExternalID)
	description := row.ExternalID
	if row.Description != nil && strings.TrimSpace(*row.Description) != "" {
		description = *row.Description
	}
	return publishedPodCloneOwnerResponse{
		ID:          row.ID,
		Type:        string(row.PrincipalType),
		Label:       label,
		Description: description,
	}
}

func sanitizeFolderNameString(input string) string {
	var builder strings.Builder
	lastDash := false
	for _, r := range input {
		isAllowed := (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
		if isAllowed {
			builder.WriteRune(r)
			lastDash = false
			continue
		}
		if builder.Len() > 0 && !lastDash {
			builder.WriteByte('-')
			lastDash = true
		}
	}
	return strings.Trim(builder.String(), "-")
}

func cloneFolderName(principal string) (string, error) {
	name := names.Normalize(principal)
	if names.ValidateFolder(name) != nil {
		name = sanitizeFolderNameString(name)
	}
	if name == "" {
		return "", fmt.Errorf("principal cannot be used as a pod folder name")
	}
	if (name[0] >= '0' && name[0] <= '9') || name[0] == '_' {
		name = "User-" + name
	}
	if len(name) > 63 {
		name = strings.TrimRight(name[:63], "-")
	}
	return name, names.ValidateFolder(name)
}

func answersMatch(answer, expected string) bool {
	return strings.EqualFold(strings.TrimSpace(answer), strings.TrimSpace(expected))
}

func pgTime(value pgtype.Timestamptz) time.Time {
	if !value.Valid {
		return time.Time{}
	}
	return value.Time
}

func uniqueInts(values []int) map[int]struct{} {
	unique := make(map[int]struct{}, len(values))
	for _, value := range values {
		unique[value] = struct{}{}
	}
	return unique
}
