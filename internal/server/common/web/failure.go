package web

import (
	"errors"
	"net/http"

	"laz/internal/server/common/apperrors"
)

func Failure(w http.ResponseWriter, err error) {
	var failure apperrors.Failure
	if !errors.As(err, &failure) {
		ServiceError(w, err)
		return
	}
	status := http.StatusInternalServerError
	switch failure.Kind {
	case apperrors.Invalid:
		status = http.StatusBadRequest
	case apperrors.Unauthenticated:
		status = http.StatusUnauthorized
	case apperrors.Forbidden:
		status = http.StatusForbidden
	case apperrors.NotFound:
		status = http.StatusNotFound
	case apperrors.Conflict:
		status = http.StatusConflict
	}
	Error(w, status, failure.Message)
}
