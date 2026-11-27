package web

import (
	"encoding/json"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"net/http"
)

type PreferencesStore interface {
	GetUserPreferences(util.UUID) (model.UserPreferences, error)
	SaveUserPreferences(util.UUID, model.UserPreferences) error
}

// Identity must come from the authenticated session, never from request data.
func UserPreferences(w http.ResponseWriter, r *http.Request, store PreferencesStore, identity util.UUID) {
	switch r.Method {
	case http.MethodGet:
		p, err := store.GetUserPreferences(identity)
		if err != nil {
			StoreError(w, err)
			return
		}
		JSON(w, http.StatusOK, p)
	case http.MethodPut:
		var input struct {
			Language model.Language  `json:"language"`
			Theme    json.RawMessage `json:"theme"`
		}
		if !DecodeStrict(w, r, &input) {
			return
		}
		p := model.UserPreferences{Language: input.Language}
		if !p.Language.Valid() {
			Error(w, http.StatusUnprocessableEntity, "unsupported language")
			return
		}
		if len(input.Theme) != 0 {
			if err := json.Unmarshal(input.Theme, &p.Theme); err != nil || !p.Theme.Valid() {
				Error(w, http.StatusUnprocessableEntity, "unsupported theme")
				return
			}
		} else {
			// Language-only clients must not reset the identity's theme.
			current, err := store.GetUserPreferences(identity)
			if err != nil {
				StoreError(w, err)
				return
			}
			p.Theme = current.Theme
		}
		if err := store.SaveUserPreferences(identity, p); err != nil {
			StoreError(w, err)
			return
		}
		JSON(w, http.StatusOK, p)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}
