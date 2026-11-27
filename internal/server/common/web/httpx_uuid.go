package web

import (
	"net/http"

	"laz/internal/common/util"
)

// ParseUUID validates an identifier at the HTTP boundary.
func ParseUUID(w http.ResponseWriter, value string) (util.UUID, bool) {
	id, err := util.Parse(value)
	if err != nil {
		Error(w, http.StatusBadRequest, "invalid UUID")
		return util.UUID{}, false
	}
	return id, true
}

// RequireUUIDs rejects omitted identifiers and null elements in identifier lists.
func RequireUUIDs(w http.ResponseWriter, ids ...util.UUID) bool {
	for _, id := range ids {
		if id.IsZero() {
			Error(w, http.StatusBadRequest, "UUID is required")
			return false
		}
	}
	return true
}
