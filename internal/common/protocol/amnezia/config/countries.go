package awgconfig

import (
	"fmt"
	"slices"
	"strings"

	"laz/internal/common/country"
)

func NormalizeCountries(values []string) ([]string, error) {
	result := make([]string, 0, len(values))
	for _, value := range values {
		code := strings.ToUpper(strings.TrimSpace(value))
		if !country.Valid(code) {
			return nil, fmt.Errorf("invalid country code %q", value)
		}
		result = append(result, code)
	}
	slices.Sort(result)
	return slices.Compact(result), nil
}
