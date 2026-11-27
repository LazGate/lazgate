package amnezia

import (
	"context"
	"fmt"
	"testing"

	amneziaproto "laz/generated/nodeproto/amnezia"
	tools "laz/internal/agent/amnezia/native"
)

func TestAgentPacketValidationCompatibility(t *testing.T) {
	fields := []struct {
		name string
		set  func(*amneziaproto.ServerConfig, uint32)
	}{
		{"jc", func(c *amneziaproto.ServerConfig, v uint32) { c.Jc = v }},
		{"jmin", func(c *amneziaproto.ServerConfig, v uint32) {
			c.Jmin = v
			if v <= 65535 {
				c.Jmax = v
			}
		}},
		{"jmax", func(c *amneziaproto.ServerConfig, v uint32) { c.Jmin = 0; c.Jmax = v }},
		{"s1", func(c *amneziaproto.ServerConfig, v uint32) { c.S1 = v }},
		{"s2", func(c *amneziaproto.ServerConfig, v uint32) { c.S2 = v }},
		{"s3", func(c *amneziaproto.ServerConfig, v uint32) { c.S3 = v }},
		{"s4", func(c *amneziaproto.ServerConfig, v uint32) { c.S4 = v }},
	}
	for _, field := range fields {
		for _, value := range []uint32{0, 1, 65535, 65536, ^uint32(0)} {
			t.Run(fmt.Sprintf("%s/%d", field.name, value), func(t *testing.T) {
				c := validServerConfig()
				field.set(c, value)
				want := ""
				if value > 65535 {
					want = fmt.Sprintf("server_config.%s must be <= 65535", field.name)
				}
				assertAgentParameterValidation(t, c, want)
			})
		}
	}
}
func TestAgentPacketValidationOrder(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*amneziaproto.ServerConfig)
		want   string
	}{
		{"numbers before headers", func(c *amneziaproto.ServerConfig) { c.Jc = 65536; c.H1 = "bad" }, "server_config.jc must be <= 65535"},
		{"headers before junk order", func(c *amneziaproto.ServerConfig) { c.H1 = "bad"; c.Jmin = 4; c.Jmax = 3 }, "H1: expected uint32 or uint32 range"},
		{"junk order before padding", func(c *amneziaproto.ServerConfig) { c.Jmin = 4; c.Jmax = 3; c.HeaderProtectionKey = "nonempty" }, "server_config.jmin must be <= server_config.jmax"},
		{"protection padding", func(c *amneziaproto.ServerConfig) { c.HeaderProtectionKey = "nonempty" }, "server_config 3.1 S1-S4 must be >= 12"},
		// Key encoding is not validated at the protobuf-to-interface boundary.
		{"protection minimum", func(c *amneziaproto.ServerConfig) {
			c.HeaderProtectionKey = "nonempty"
			c.S1 = 12
			c.S2 = 12
			c.S3 = 12
			c.S4 = 12
		}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := validServerConfig()
			tc.change(c)
			assertAgentParameterValidation(t, c, tc.want)
		})
	}
}
func assertAgentParameterValidation(t *testing.T, c *amneziaproto.ServerConfig, want string) {
	t.Helper()
	ft := &fakeTools{err: map[string]error{}, dump: tools.InterfaceState{ListenPort: uint16(c.ListenPort)}}
	result := newConfiguration(ft).EditServerConfig(context.Background(), &amneziaproto.EditServerConfig{ServerConfig: c})
	if result.GetError() != want {
		t.Fatalf("got %q, want %q", result.GetError(), want)
	}
	if want != "" {
		if result.GetStatus() != "rejected" || len(ft.ops) != 0 {
			t.Fatalf("invalid config reached runtime: %v / %v", result, ft.ops)
		}
	} else if result.GetStatus() != "applied" {
		t.Fatalf("valid config rejected: %v", result)
	}
}
