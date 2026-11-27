package model

import (
	"regexp"

	"laz/internal/server/common/apperrors"
)

var namePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

func ValidateName(field, value string) error {
	if !namePattern.MatchString(value) {
		return apperrors.ValidationError(field + " must contain only Latin letters, digits, hyphen, dot or underscore")
	}
	return nil
}
