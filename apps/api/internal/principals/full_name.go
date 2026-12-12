package principals

import "strings"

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
