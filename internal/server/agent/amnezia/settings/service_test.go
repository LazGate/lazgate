package amneziasettings

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
	"net/netip"
	"strings"
	"testing"

	store "laz/internal/server/storage"
)

func TestCountriesPersistAndReachAgent(t *testing.T) {
	st, c, _ := fixture(t)
	in := Input{EndpointHost: c.EndpointHost, EndpointPort: c.EndpointPort, ServerIPv4: c.ServerIPv4, Prefix: 24,
		MTU: c.MTU, Keepalive: c.PersistentKeepalive, JC: c.JC, JMin: c.JMin, JMax: c.JMax,
		S1: c.S1, S2: c.S2, S3: c.S3, S4: c.S4, H1: c.H1, H2: c.H2, H3: c.H3, H4: c.H4,
		RouteMode: "all", IPv6Mode: "off", BlockedCountries: []string{"nl", "DE", "NL"}, ProtectInternal: true}
	next, err := in.Apply(c)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := Candidate(st, next, c.ConfigVersionMS)
	if err != nil {
		t.Fatal(err)
	}
	if err := Publish(st, saved, c.ConfigVersionMS, nil); err != nil {
		t.Fatal(err)
	}
	actual, err := st.GetAmneziaWGNodeConfig(c.NodeID)
	if err != nil {
		t.Fatal(err)
	}
	if actual.BlockedCountriesJSON != `["DE","NL"]` {
		t.Fatal(actual.BlockedCountriesJSON)
	}
	command, err := EditServerConfig(saved)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(command.ServerConfig.BlockedCountries)
	if !actual.ProtectInternal || !command.ServerConfig.ProtectInternal {
		t.Fatal("internal protection not persisted or sent")
	}
	if string(raw) != actual.BlockedCountriesJSON {
		t.Fatal(string(raw))
	}
	in.BlockedCountries = []string{"XX;reboot"}
	if _, err := in.Apply(c); err == nil {
		t.Fatal("invalid country accepted")
	}
}

func fixture(t *testing.T) (*store.SecureStore, model.AmneziaWGNodeConfig, model.Connection) {
	t.Helper()
	raw, err := store.OpenSQLite(t.TempDir() + "/db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	st, err := store.WrapSecrets(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	node, err := st.CreateNode(model.Node{Name: "AWG", Type: model.NodeTypeNativeAmneziaWG})
	if err != nil {
		t.Fatal(err)
	}
	config, err := st.CreateAmneziaWGNodeConfig(model.AmneziaWGNodeConfig{NodeID: node.ID, EndpointHost: "vpn.example.com", EndpointPort: 51820, ServerPrivateKey: "private", ServerPublicKey: "public", HeaderProtectionKey: base64.StdEncoding.EncodeToString(make([]byte, 32)), JC: 4, JMin: 40, JMax: 70, S1: 12, S2: 12, S3: 12, S4: 12, H1: "1", H2: "2", H3: "3", H4: "4"})
	if err != nil {
		t.Fatal(err)
	}
	user, err := st.CreateUser(model.User{Username: "test"})
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := st.CreateConnectionBundle(model.ConnectionBundle{ExpectedNodeConfigVersionMS: config.ConfigVersionMS, Connection: model.Connection{UserID: user.ID, NodeID: node.ID, Name: "Phone", Protocol: model.ProtocolAmneziaWG}, AmneziaWGMaterial: &model.AmneziaWGConnectionMaterial{ClientPrivateKey: "client-private", ClientPublicKey: "client-public", PresharedKey: "psk", AssignedIPv4: "10.8.1.2"}, Configs: []model.IssuedConfig{{Kind: model.ConfigAmneziaConf, Name: "Phone", Config: "old", Slug: "awg-conf"}}})
	if err != nil {
		t.Fatal(err)
	}
	return st, config, bundle.Connection
}

func TestPublishReissuesProfilesAndTracksAppliedRevision(t *testing.T) {
	st, c, connection := fixture(t)
	version := c.ConfigVersionMS
	c.H1 = "100-200"
	c.I1 = "<r 2><b 0x0100>"
	c.DNS = "9.9.9.9"
	c.EndpointPort = 51900
	c.ListenPort = 51900
	c.PersistentKeepalive = 0
	c.TimingsJSON = `{"RekeyTimeout":"3-7"}`
	c.RandomTrailers = true
	saved, err := Candidate(st, c, version)
	if err != nil {
		t.Fatal(err)
	}
	if err := Publish(st, saved, version, nil); err != nil {
		t.Fatal(err)
	}
	if saved.ConfigVersionMS <= version || saved.AppliedConfigVersionMS >= saved.ConfigVersionMS {
		t.Fatal("wrong revision state")
	}
	loaded, err := st.GetAmneziaWGNodeConfig(c.NodeID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.H1 != c.H1 || loaded.HeaderProtectionKey != c.HeaderProtectionKey || loaded.ListenPort != 51900 {
		t.Fatal("configuration changed in storage")
	}
	var found bool
	configs, err := st.ListIssuedConfigs()
	if err != nil {
		t.Fatal(err)
	}
	for _, issued := range configs {
		if issued.ConnectionID == connection.ID {
			found = true
			for _, value := range []string{"I1 = <r 2><b 0x0100>", "H1 = 100-200", "DNS = 9.9.9.9", "Endpoint = vpn.example.com:51900", "PersistentKeepalive = 0", "RekeyTimeout = 3-7"} {
				if !strings.Contains(issued.Config, value) {
					t.Fatalf("missing %s", value)
				}
			}
		}
	}
	if !found {
		t.Fatal("missing issued configuration")
	}
	if err := st.SetAmneziaWGConfigResult(c.NodeID, version, util.UUID{}); err != nil {
		t.Fatal(err)
	}
	loaded, _ = st.GetAmneziaWGNodeConfig(c.NodeID)
	if loaded.AppliedConfigVersionMS == saved.ConfigVersionMS {
		t.Fatal("stale ACK applied new revision")
	}
	if err := st.SetAmneziaWGConfigResult(c.NodeID, saved.ConfigVersionMS, util.UUID{}); err != nil {
		t.Fatal(err)
	}
	loaded, _ = st.GetAmneziaWGNodeConfig(c.NodeID)
	if loaded.AppliedConfigVersionMS != saved.ConfigVersionMS {
		t.Fatal("missing ACK revision")
	}
	if err := Publish(st, c, version, nil); !errors.Is(err, storageerrors.ErrConflict) {
		t.Fatalf("stale update: %v", err)
	}
}

func TestInputKeepsMappedListenPortForUnrelatedChanges(t *testing.T) {
	_, c, _ := fixture(t)
	c.EndpointPort, c.ListenPort = 18520, 51820
	input := Input{EndpointHost: c.EndpointHost, EndpointPort: c.EndpointPort, DNS: "9.9.9.9",
		ServerIPv4: "10.8.1.1", Prefix: 24, MTU: 1376, RouteMode: "all", IPv6Mode: "off",
		JC: 4, JMin: 40, JMax: 70, S1: 12, S2: 12, S3: 12, S4: 12, H1: "1", H2: "2", H3: "3", H4: "4"}
	updated, err := input.Apply(c)
	if err != nil || updated.ListenPort != 51820 {
		t.Fatalf("unrelated edit changed runtime port: port=%d err=%v", updated.ListenPort, err)
	}
	input.EndpointPort = 51900
	updated, err = input.Apply(c)
	if err != nil || updated.ListenPort != 51900 {
		t.Fatalf("port edit did not change runtime port: port=%d err=%v", updated.ListenPort, err)
	}
}

func TestRejectConflictingPoolAndInvalidParameters(t *testing.T) {
	for _, update := range []func(*model.AmneziaWGNodeConfig){func(c *model.AmneziaWGNodeConfig) { c.ServerIPv4 = "10.8.1.2" }, func(c *model.AmneziaWGNodeConfig) { c.ServerIPv4 = "10.9.0.1"; c.ClientIPv4CIDR = "10.9.0.0/24" }, func(c *model.AmneziaWGNodeConfig) { c.H1 = "2-4" }, func(c *model.AmneziaWGNodeConfig) { c.I1 = "<r 0>" }, func(c *model.AmneziaWGNodeConfig) { c.S1 = 11 }} {
		st, c, _ := fixture(t)
		version := c.ConfigVersionMS
		update(&c)
		if _, err := Candidate(st, c, version); err == nil {
			t.Fatal("invalid configuration accepted")
		}
		loaded, _ := st.GetAmneziaWGNodeConfig(c.NodeID)
		if loaded.ConfigVersionMS != version {
			t.Fatal("invalid update persisted")
		}
	}
}

func TestRouteExclusionUsesIPSet(t *testing.T) {
	routes, err := Routes("exclude", "10.0.0.0/8,192.168.0.0/16", "include", "2001:db8::/32")
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"10.1.2.3", "192.168.1.1", "9.9.9.9", "2001:db8::1"} {
		contains := false
		for _, raw := range strings.Split(routes, ", ") {
			contains = contains || netip.MustParsePrefix(raw).Contains(netip.MustParseAddr(value))
		}
		want := value == "9.9.9.9" || value == "2001:db8::1"
		if contains != want {
			t.Fatalf("wrong route for %s", value)
		}
	}
}
