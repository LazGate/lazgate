package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"laz/internal/common/util"
	"laz/internal/server/common/ddns"
	"laz/internal/server/common/model"
	store "laz/internal/server/storage"
)

func TestPublicAddressesInNodeListAndSummary(t *testing.T) {
	ctx := context.Background()
	raw, err := store.OpenSQLite(t.TempDir() + "/data.db")
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	st, err := store.WrapSecrets(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	entry := ddns.Entry{ID: util.New(), Name: "DNS", Provider: ddns.Dynv6, Domain: "v6.rocks", Subdomain: "harbor", ZoneID: "42", Token: "test-token"}
	if err = st.SaveDDNS(ctx, entry, true); err != nil {
		t.Fatal(err)
	}
	type fields struct {
		Host string `json:"endpoint_host"`
		IPv4 string `json:"public_ipv4"`
		IPv6 string `json:"public_ipv6"`
	}
	cases := []struct {
		kind model.NodeType
		want fields
	}{
		{model.NodeTypeNativeHy2, fields{Host: "hy2.harbor.v6.rocks", IPv4: "8.8.8.8", IPv6: "2001:4860:4860::8888"}},
		{model.NodeTypeNativeAmneziaWG, fields{Host: "9.9.9.9", IPv4: "9.9.9.9"}},
		{model.NodeTypeNativeMasque, fields{Host: "2606:4700:4700::1111", IPv6: "2606:4700:4700::1111"}},
	}
	want := make(map[util.UUID]fields)
	for _, tc := range cases {
		node, err := st.CreateNode(model.Node{Name: string(tc.kind), Type: tc.kind})
		if err != nil {
			t.Fatal(err)
		}
		want[node.ID] = tc.want
		switch tc.kind {
		case model.NodeTypeNativeHy2:
			_, err = st.CreateHysteria2NodeConfig(model.Hysteria2NodeConfig{NodeID: node.ID, EndpointHost: tc.want.Host, EndpointPort: 443})
			if err == nil {
				host := ddns.Host{EntryID: entry.ID, NodeID: node.ID, Name: tc.want.Host, IPv4: tc.want.IPv4, IPv6: tc.want.IPv6}
				if _, err = st.ReserveDDNSHost(ctx, host); err == nil {
					err = st.ReadyDDNSHost(ctx, host)
				}
			}
		case model.NodeTypeNativeAmneziaWG:
			_, err = st.CreateAmneziaWGNodeConfig(model.AmneziaWGNodeConfig{NodeID: node.ID, EndpointHost: tc.want.Host})
		case model.NodeTypeNativeMasque:
			_, err = st.CreateMasqueNodeConfig(model.MasqueNodeConfig{NodeID: node.ID, EndpointHost: tc.want.Host})
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	app := &App{store: st}
	list := httptest.NewRecorder()
	app.nodes(list, httptest.NewRequest(http.MethodGet, "/nodes", nil))
	var response struct {
		Items []struct {
			ID util.UUID `json:"id"`
			fields
		} `json:"items"`
	}
	if err = json.Unmarshal(list.Body.Bytes(), &response); list.Code != http.StatusOK || err != nil || len(response.Items) != len(want) {
		t.Fatalf("list: %d %v %s", list.Code, err, list.Body.String())
	}
	for _, node := range response.Items {
		if node.fields != want[node.ID] {
			t.Errorf("list: got %+v, want %+v", node.fields, want[node.ID])
		}
		summary := httptest.NewRecorder()
		app.nodeDetails(summary, httptest.NewRequest(http.MethodGet, "/nodes/"+node.ID.String(), nil), node.ID)
		var result struct{ Node fields }
		if err = json.Unmarshal(summary.Body.Bytes(), &result); summary.Code != http.StatusOK || err != nil || result.Node != want[node.ID] {
			t.Errorf("summary: got %d %+v %v, want %+v", summary.Code, result.Node, err, want[node.ID])
		}
	}
}

type nodeAddressResolver func(context.Context, string, string) ([]netip.Addr, error)

func (resolve nodeAddressResolver) LookupNetIP(ctx context.Context, family, host string) ([]netip.Addr, error) {
	return resolve(ctx, family, host)
}

func TestResolveNodePublicIPs(t *testing.T) {
	resolved, unavailable := util.New(), util.New()
	addresses := map[util.UUID]model.NodePublicAddress{
		resolved:    {EndpointHost: "vpn.example.com"},
		unavailable: {EndpointHost: "unavailable.example.com"},
	}
	resolver := nodeAddressResolver(func(_ context.Context, _, host string) ([]netip.Addr, error) {
		if host == "unavailable.example.com" {
			return nil, errors.New("DNS unavailable")
		}
		return []netip.Addr{netip.MustParseAddr("10.0.0.1"), netip.MustParseAddr("9.9.9.9"), netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("2606:4700:4700::1111")}, nil
	})
	resolveNodePublicIPs(context.Background(), resolver, addresses)
	if got := addresses[resolved]; got.IPv4 != "1.1.1.1" || got.IPv6 != "2606:4700:4700::1111" {
		t.Fatalf("resolved addresses: %+v", got)
	}
	if got := addresses[unavailable]; got != (model.NodePublicAddress{EndpointHost: "unavailable.example.com"}) {
		t.Fatalf("lost endpoint when DNS lookup failed: %+v", got)
	}
}
