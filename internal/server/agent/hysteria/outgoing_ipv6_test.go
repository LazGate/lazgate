package hysteria

import (
	hy2config "laz/internal/common/protocol/hysteria/config"
	"testing"
)

func TestOutgoingIPv6Configuration(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		for _, existing := range []bool{false, true} {
			c := hy2config.Defaults()
			if existing {
				c.Outbounds = []hy2config.Outbound{{Name: "custom", Type: "direct", Mode: "6"}}
			}
			hy2config.SetOutgoingIPv6(&c, enabled)
			want := "4"
			if enabled {
				want = "auto"
			}
			if len(c.Outbounds) != 1 || c.Outbounds[0].Mode != want {
				t.Fatal(c.Outbounds)
			}
			if err := hy2config.Validate(c); err != nil {
				t.Fatal(err)
			}
		}
	}
}
