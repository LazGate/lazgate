package awgconfig

import (
	"fmt"
	"slices"
	"strings"

	"golang.org/x/text/language"
)

func NormalizeCountries(values []string) ([]string, error) {
	result := make([]string, 0, len(values))
	for _, value := range values {
		code := strings.ToUpper(strings.TrimSpace(value))
		region, err := language.ParseRegion(code)
		if len(code) != 2 || err != nil || !region.IsCountry() {
			return nil, fmt.Errorf("invalid country code %q", value)
		}
		result = append(result, code)
	}
	slices.Sort(result)
	return slices.Compact(result), nil
}
