package subscriptions

import (
	"strings"

	"laz/internal/common/country"

	"laz/internal/server/common/model"
)

func ConfigName(node model.Node, connectionName, exitRegion string) string {
	parts := []string{}
	if name := strings.TrimSpace(connectionName); name != "" {
		parts = append(parts, name)
	}
	flags := []string{}
	for _, region := range []string{node.Region, exitRegion} {
		code := strings.ToUpper(strings.TrimSpace(region))
		if country.Valid(code) {
			flags = append(flags, string([]rune{0x1F1E6 + rune(code[0]-'A'), 0x1F1E6 + rune(code[1]-'A')}))
		}
	}
	if len(flags) > 0 {
		parts = append(parts, strings.Join(flags, " → "))
	}
	if name := strings.TrimSpace(node.Name); name != "" {
		parts = append(parts, name)
	}
	return strings.Join(parts, " ")
}
