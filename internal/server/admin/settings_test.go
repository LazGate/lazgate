package admin

import (
	"errors"
	"laz/internal/server/common/model"
	"laz/internal/server/common/settings"
	"laz/internal/server/common/storageerrors"
	"reflect"
	"strings"
	"testing"
)

type memoryStore struct {
	value model.ApplicationSettings
	err   error
}

func (s *memoryStore) GetApplicationSettings() (model.ApplicationSettings, error) {
	return s.value, s.err
}
func (s *memoryStore) SaveApplicationSettings(v model.ApplicationSettings) error {
	s.value = v
	s.err = nil
	return nil
}

func TestDefaultsAndValidation(t *testing.T) {
	defaults := (model.ApplicationSettings{Name: "LazGate"}).WithTelemetryDefaults()
	db := &memoryStore{err: storageerrors.ErrNotFound}
	service := settings.New(db, defaults)
	if got, err := service.Get(); err != nil || !reflect.DeepEqual(got, defaults) {
		t.Fatalf("%+v %v", got, err)
	}
	db.err = errors.New("storage unavailable")
	if _, err := service.Get(); err == nil {
		t.Fatal("storage failure hidden by defaults")
	}
	value := defaults
	value.Name = " Updated "
	if err := SaveSettings(db, value); err != nil {
		t.Fatal(err)
	}
	if db.value.Name != "Updated" {
		t.Fatal(db.value)
	}
	for _, change := range []func(*model.ApplicationSettings){
		func(v *model.ApplicationSettings) { v.Name = " " },
		func(v *model.ApplicationSettings) { v.Name = "a\nb" },
		func(v *model.ApplicationSettings) { v.TelemetryRetentionDays = 0 },
		func(v *model.ApplicationSettings) { v.TelemetryRetentionDays = 366 },
		func(v *model.ApplicationSettings) { v.BlankPageHTML = strings.Repeat("x", 65537) },
	} {
		v := defaults
		change(&v)
		if ValidateSettings(v) == nil {
			t.Fatalf("accepted invalid settings: %+v", v)
		}
	}
}

func TestAgentSettingsValidationIsAtomic(t *testing.T) {
	valid := (model.ApplicationSettings{Name: "LazGate"}).WithTelemetryDefaults()
	fields := []func(*model.ApplicationSettings, int){
		func(v *model.ApplicationSettings, n int) { v.TelemetryRetentionDays = n },
		func(v *model.ApplicationSettings, n int) { v.AvailabilityRetentionDays = n },
		func(v *model.ApplicationSettings, n int) { v.TrafficRetentionDays = n },
		func(v *model.ApplicationSettings, n int) { v.TelemetryIntervalSeconds = n },
		func(v *model.ApplicationSettings, n int) { v.HeartbeatIntervalSeconds = n },
	}
	for i, set := range fields {
		low, high := 1, 365
		if i >= 3 {
			low, high = 5, 3600
		}
		for _, n := range []int{-1, 0, low - 1, high + 1, int(^uint(0) >> 1)} {
			db := &memoryStore{value: valid}
			changed := valid
			changed.Name = "Changed"
			set(&changed, n)
			if err := SaveSettings(db, changed); err == nil || !reflect.DeepEqual(db.value, valid) {
				t.Fatalf("partial/invalid save for field %d value %d", i, n)
			}
		}
		for _, n := range []int{low, high} {
			changed := valid
			set(&changed, n)
			if err := ValidateSettings(changed); err != nil {
				t.Fatal(err)
			}
		}
	}
}
