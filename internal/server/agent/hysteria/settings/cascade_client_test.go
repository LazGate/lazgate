package hysteriasettings

import (
	"reflect"
	"testing"

	"gopkg.in/yaml.v3"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

func TestCascadeClientExitTransport(t *testing.T) {
	id := util.New()
	c := model.Hysteria2NodeConfig{EndpointHost: "exit.example.org", EndpointPort: 443, ObfsEnabled: true, ObfsPassword: "example",
		SettingsJSON: `{"quic":{"initStreamReceiveWindow":1048576,"maxStreamReceiveWindow":16777216,"initConnReceiveWindow":4194304,"maxConnReceiveWindow":33554432,"maxIdleTimeout":"45s","disablePathMTUDiscovery":true,"maxIncomingStreams":4096},"congestion":{"type":"bbr","bbrProfile":"conservative"},"bandwidth":{"up":"100 mbps"}}`}
	m := model.Hysteria2ConnectionMaterial{Password: "sample"}
	raw, err := CascadeClient(c, id, m)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err = yaml.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"server": "exit.example.org:443", "auth": id.String() + ":sample", "lazy": false,
		"tls":        map[string]any{"sni": "exit.example.org"},
		"obfs":       map[string]any{"type": "salamander", "salamander": map[string]any{"password": "example"}},
		"quic":       map[string]any{"initStreamReceiveWindow": 1048576, "maxStreamReceiveWindow": 16777216, "initConnReceiveWindow": 4194304, "maxConnReceiveWindow": 33554432, "maxIdleTimeout": "45s", "disablePathMTUDiscovery": true},
		"congestion": map[string]any{"type": "bbr", "bbrProfile": "conservative"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected client settings: %#v", got)
	}
	for _, invalid := range []string{"", "{"} {
		c.SettingsJSON = invalid
		if _, err = CascadeClient(c, id, m); err == nil {
			t.Fatal("missing or malformed exit settings accepted")
		}
	}
}
