package main

import (
	"encoding/json"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"

	store "laz/internal/server/storage"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestInitialSettingsOnlySeedEmptyStore(t *testing.T) {
	dir := t.TempDir()
	st, err := store.OpenSQLite(filepath.Join(dir, "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	v := (model.ApplicationSettings{Name: "Мой VPN", BlankPageHTML: "<h1>Private</h1>"}).WithTelemetryDefaults()
	v.TelemetryRetentionDays = 7
	v.AvailabilityRetentionDays = 45
	v.TrafficRetentionDays = 60
	v.TelemetryIntervalSeconds = 120
	v.HeartbeatIntervalSeconds = 40
	raw, _ := json.Marshal(v)
	path := filepath.Join(dir, "settings.json")
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err = initializeApplicationSettings(st, path); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetApplicationSettings()
	if err != nil || !reflect.DeepEqual(got, v) {
		t.Fatal(got, err)
	}
	p, err := st.GetAgentSettings()
	if err != nil || p.Telemetry.RetentionDays != 7 || p.Telemetry.CollectionIntervalSeconds != 120 || p.Telemetry.HeartbeatIntervalSeconds != 40 {
		t.Fatal(p, err)
	}
	v.Name = "Changed"
	if err = st.SaveApplicationSettings(v); err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err = initializeApplicationSettings(st, path); err != nil {
		t.Fatal(err)
	}
	got, err = st.GetApplicationSettings()
	if err != nil || !reflect.DeepEqual(got, v) {
		t.Fatal(got, err)
	}
}

func TestInitialSettingsRejectInvalidBeforeSaving(t *testing.T) {
	dir := t.TempDir()
	st, err := store.OpenSQLite(filepath.Join(dir, "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	path := filepath.Join(dir, "settings.json")
	if err = os.WriteFile(path, []byte(`{"name":"Test","telemetry_retention_days":0}`), 0600); err != nil {
		t.Fatal(err)
	}
	if initializeApplicationSettings(st, path) == nil {
		t.Fatal("invalid settings accepted")
	}
	if _, err = st.GetApplicationSettings(); err != storageerrors.ErrNotFound {
		t.Fatal(err)
	}
}
