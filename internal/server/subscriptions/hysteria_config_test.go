package subscriptions

import (
	"net/url"
	"testing"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

func TestURIUsesCanonicalConnectionUUID(t *testing.T) {
	id := util.MustParse("76e21bc1-6e09-46ad-9b6e-dba8fe2e15d9")
	config, err := URI(model.Hysteria2NodeConfig{EndpointHost: "vpn.example", EndpointPort: 443}, id, "password", "Phone")
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(config)
	if err != nil {
		t.Fatal(err)
	}
	if u.User.Username() != id.String()+":password" || u.Host != "vpn.example:443" {
		t.Fatalf("URI=%s", config)
	}
}
