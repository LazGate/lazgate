package amneziaconfig

import (
	"encoding/base64"
	"fmt"
	"testing"

	"laz/internal/server/common/model"
)

func validNodeConfig() model.AmneziaWGNodeConfig {
	return model.AmneziaWGNodeConfig{EndpointHost: "vpn.example", EndpointPort: 51820,
		ServerPrivateKey: "private", ServerPublicKey: "public", H1: "1", H2: "2", H3: "3", H4: "4"}
}

// These expectations pin the server boundary, including legacy error wording
// and the fact that zero numeric packet parameters are accepted.
func TestNodePacketValidationCompatibility(t *testing.T) {
	fields := []struct {
		name string
		set  func(*model.AmneziaWGNodeConfig, int)
	}{
		{"jc", func(c *model.AmneziaWGNodeConfig, v int) { c.JC = v }},
		{"jmin", func(c *model.AmneziaWGNodeConfig, v int) {
			c.JMin = v
			if v >= 0 && v <= 65535 {
				c.JMax = v
			}
		}},
		{"jmax", func(c *model.AmneziaWGNodeConfig, v int) { c.JMax = v }},
		{"s1", func(c *model.AmneziaWGNodeConfig, v int) { c.S1 = v }},
		{"s2", func(c *model.AmneziaWGNodeConfig, v int) { c.S2 = v }},
		{"s3", func(c *model.AmneziaWGNodeConfig, v int) { c.S3 = v }},
		{"s4", func(c *model.AmneziaWGNodeConfig, v int) { c.S4 = v }},
	}
	for _, field := range fields {
		for _, value := range []int{-1, 0, 1, 65535, 65536} {
			t.Run(fmt.Sprintf("%s/%d", field.name, value), func(t *testing.T) {
				c := validNodeConfig()
				field.set(&c, value)
				want := ""
				if value < 0 || value > 65535 {
					want = fmt.Sprintf("amneziawg %s must be between 1 and 65535", field.name)
				}
				assertNodeValidation(t, c, want)
			})
		}
	}
}
func TestNodePacketValidationOrder(t *testing.T) {
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	for _, tc := range []struct {
		name   string
		change func(*model.AmneziaWGNodeConfig)
		want   string
	}{
		{"headers before numbers", func(c *model.AmneziaWGNodeConfig) { c.H1 = "bad"; c.JC = -1 }, "H1: expected uint32 or uint32 range"},
		{"key before padding", func(c *model.AmneziaWGNodeConfig) { c.HeaderProtectionKey = "bad" }, "amneziawg header protection key must encode 32 bytes"},
		{"padding before numbers", func(c *model.AmneziaWGNodeConfig) { c.HeaderProtectionKey = key; c.JC = -1 }, "amneziawg 3.1 S1-S4 must be >= 12"},
		{"junk order", func(c *model.AmneziaWGNodeConfig) { c.JMin = 2; c.JMax = 1 }, "amneziawg jmin must be <= jmax"},
		{"protection off", func(c *model.AmneziaWGNodeConfig) { c.S1 = 11 }, ""},
		{"protection minimum", func(c *model.AmneziaWGNodeConfig) {
			c.HeaderProtectionKey = key
			c.S1 = 12
			c.S2 = 12
			c.S3 = 12
			c.S4 = 12
		}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) { c := validNodeConfig(); tc.change(&c); assertNodeValidation(t, c, tc.want) })
	}
	for i := 0; i < 4; i++ {
		t.Run(fmt.Sprintf("protected s%d", i+1), func(t *testing.T) {
			c := validNodeConfig()
			c.HeaderProtectionKey = key
			c.S1 = 12
			c.S2 = 12
			c.S3 = 12
			c.S4 = 12
			fields := []*int{&c.S1, &c.S2, &c.S3, &c.S4}
			*fields[i] = 11
			assertNodeValidation(t, c, "amneziawg 3.1 S1-S4 must be >= 12")
		})
	}
}
func assertNodeValidation(t *testing.T, c model.AmneziaWGNodeConfig, want string) {
	t.Helper()
	err := ValidateNodeConfig(c)
	got := ""
	if err != nil {
		got = err.Error()
	}
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
