package subscriptions

import (
	"strings"

	"golang.org/x/text/language"

	"laz/internal/server/common/model"
)

func ConfigName(node model.Node, connectionName string) string {
	parts := []string{}
	if name := strings.TrimSpace(connectionName); name != "" {
		parts = append(parts, name)
	}
	regionCode := strings.ToUpper(strings.TrimSpace(node.Region))
	// Older nodes may store a location suffix, for example NL-Amsterdam.
	if i := strings.IndexAny(regionCode, "-_/ "); i >= 0 {
		regionCode = regionCode[:i]
	}
	if region, err := language.ParseRegion(regionCode); err == nil && region.IsCountry() && len(regionCode) == 2 {
		parts = append(parts, string([]rune{0x1F1E6 + rune(regionCode[0]-'A'), 0x1F1E6 + rune(regionCode[1]-'A')}))
	}
	if name := strings.TrimSpace(node.Name); name != "" {
		parts = append(parts, name)
	}
	return strings.Join(parts, " ")
}
