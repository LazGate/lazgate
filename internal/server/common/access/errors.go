package access

import "laz/internal/server/common/apperrors"

type ValidationError = apperrors.ValidationError

var ErrForbidden = ValidationError("forbidden")
var ErrConnectionLimitReached = ValidationError("connection limit reached")
