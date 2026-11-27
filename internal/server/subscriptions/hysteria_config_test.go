package subscriptions

import (
	"net/url"
	"testing"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

func TestIssuedConfigUsesCanonicalConnectionUUID(t *testing.T) {
	id := util.MustParse("76e21bc1-6e09-46ad-9b6e-dba8fe2e15d9")
	config := NewIssuedConfig(model.Hysteria2NodeConfig{EndpointHost: "vpn.example", EndpointPort: 443}, id, "password", "Phone")
	if config.ConnectionID != id {
		t.Fatalf("connection ID=%s", config.ConnectionID)
	}
	u, err := url.Parse(config.Config)
	if err != nil {
		t.Fatal(err)
	}
	if u.User.Username() != id.String()+":password" || u.Host != "vpn.example:443" {
		t.Fatalf("URI=%s", config.Config)
	}
}
