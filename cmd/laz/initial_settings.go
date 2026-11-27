package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"laz/internal/server/admin"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
	"os"
)

type initialSettingsStore interface {
	GetApplicationSettings() (model.ApplicationSettings, error)
	SaveApplicationSettings(model.ApplicationSettings) error
}

func initializeApplicationSettings(st initialSettingsStore, path string) error {
	if path == "" {
		return nil
	}
	_, err := st.GetApplicationSettings()
	if err == nil {
		return nil
	}
	if !errors.Is(err, storageerrors.ErrNotFound) {
		return fmt.Errorf("read application settings: %w", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read initial settings: %w", err)
	}
	var settings model.ApplicationSettings
	if err := json.Unmarshal(raw, &settings); err != nil {
		return fmt.Errorf("decode initial settings: %w", err)
	}
	if err := admin.SaveSettings(st, settings); err != nil {
		return fmt.Errorf("initialize application settings: %w", err)
	}
	return nil
}
