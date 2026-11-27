package store

import (
	"database/sql"
	"errors"
	"fmt"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

func (s *SQLStore) GetUserPreferences(id util.UUID) (model.UserPreferences, error) {
	p := model.DefaultUserPreferences()
	err := s.authQueryRow(`select language, theme from user_preferences where identity_id = ?`, id).Scan(&p.Language, &p.Theme)
	if errors.Is(err, sql.ErrNoRows) {
		return p, nil
	}
	return p, err
}

func (s *SQLStore) SaveUserPreferences(id util.UUID, p model.UserPreferences) error {
	if !p.Language.Valid() {
		return fmt.Errorf("unsupported language")
	}
	if !p.Theme.Valid() {
		return fmt.Errorf("unsupported theme")
	}
	_, err := s.authExec(`insert into user_preferences(identity_id, language, theme) values (?, ?, ?) on conflict(identity_id) do update set language = excluded.language, theme = excluded.theme`, id, p.Language, p.Theme)
	return err
}

func (s *SecureStore) GetUserPreferences(id util.UUID) (model.UserPreferences, error) {
	return s.inner.GetUserPreferences(id)
}

func (s *SecureStore) SaveUserPreferences(id util.UUID, p model.UserPreferences) error {
	return s.inner.SaveUserPreferences(id, p)
}
