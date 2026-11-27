package settings

import (
	"errors"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
)

type Store interface {
	GetApplicationSettings() (model.ApplicationSettings, error)
}
type Service struct {
	store    Store
	defaults model.ApplicationSettings
}

func New(st Store, defaults model.ApplicationSettings) *Service {
	return &Service{store: st, defaults: defaults.WithTelemetryDefaults()}
}
func (s *Service) Get() (model.ApplicationSettings, error) {
	result, err := s.store.GetApplicationSettings()
	if errors.Is(err, storageerrors.ErrNotFound) {
		return s.defaults, nil
	}
	return result, err
}
