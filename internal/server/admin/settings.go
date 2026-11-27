package admin

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"laz/internal/server/common/availability"
	"laz/internal/server/common/model"
)

type SettingsStore interface {
	SaveApplicationSettings(model.ApplicationSettings) error
}

func ValidateSettings(v model.ApplicationSettings) error {
	if err := availability.Validate(v.MonitoringCountries, v.MonitoringIntervalMinutes); err != nil {
		return err
	}
	if strings.TrimSpace(v.Name) == "" || utf8.RuneCountInString(v.Name) > 80 || strings.ContainsAny(v.Name, "\r\n\x00") {
		return fmt.Errorf("Название должно содержать от 1 до 80 символов без перевода строки")
	}
	if len(v.BlankPageHTML) > 65536 || !utf8.ValidString(v.BlankPageHTML) {
		return fmt.Errorf("HTML заглушки должен быть в UTF-8 и не превышать 64 КиБ")
	}
	for _, days := range []int{v.TelemetryRetentionDays, v.AvailabilityRetentionDays, v.TrafficRetentionDays} {
		if days < 1 || days > 365 {
			return fmt.Errorf("Срок хранения: целое число от 1 до 365 дней")
		}
	}
	for _, seconds := range []int{v.TelemetryIntervalSeconds, v.HeartbeatIntervalSeconds} {
		if seconds < 5 || seconds > 3600 {
			return fmt.Errorf("Интервал: целое число от 5 до 3600 секунд")
		}
	}
	return nil
}

func SaveSettings(st SettingsStore, v model.ApplicationSettings) error {
	v.Name = strings.TrimSpace(v.Name)
	if err := ValidateSettings(v); err != nil {
		return err
	}
	return st.SaveApplicationSettings(v)
}
