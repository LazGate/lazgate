package operations

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	awgsettings "laz/internal/server/agent/amnezia/settings"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/ddns"
	"laz/internal/server/common/model"
	"strings"
	"testing"
)

func TestInstallationInputEditingPreservesCheckpointIdentity(t *testing.T) {
	id := util.New()
	raw := json.RawMessage(`{"node_id":"` + id.String() + `","installation_id":"` + util.New().String() + `","private_key":"immutable-key","input":{"ssh_host":"192.0.2.1","ssh_port":22,"public_domain":"old.example"}}`)
	bootstrap, err := ReinstallationBootstrap(util.New(), "hysteria", raw, provisioning.SSHConfig{Host: "192.0.2.1", User: "root", Password: "old-password"})
	if err != nil {
		t.Fatal(err)
	}
	updated, err := EditInstallationInput(bootstrap, func(input json.RawMessage, access *provisioning.SSHConfig) (json.RawMessage, error) {
		access.Password = "new-password"
		var data map[string]any
		_ = json.Unmarshal(input, &data)
		data["public_domain"] = "new.example"
		return json.Marshal(data)
	})
	if err != nil {
		t.Fatal(err)
	}
	var job BootstrapJob
	_ = json.Unmarshal(updated.Payload, &job)
	var state struct {
		NodeID util.UUID `json:"node_id"`
		Key    string    `json:"private_key"`
	}
	_ = json.Unmarshal(job.Seed, &state)
	if updated.ID != bootstrap.ID || updated.Type != bootstrap.Type || state.NodeID != id || state.Key != "immutable-key" || job.Access.Password != "new-password" {
		t.Fatal("execution identity changed")
	}
	system := PrepareInstallSystem(util.New(), provisioning.SSHConfig{Host: "192.0.2.1", PrivateKey: "management"}, false, nil, queue.Message{ID: util.New(), Type: "hysteria.install.write_config", Payload: []byte(`{"state":` + string(raw) + `}`)})
	input, _, err := InstallationInput(system)
	if err != nil || len(input) == 0 {
		t.Fatal(string(input), err)
	}
}

func TestEditedUpgradeDecisionReachesBootstrapAndSystem(t *testing.T) {
	seed := json.RawMessage(`{"input":{"ssh_host":"192.0.2.1","ssh_port":22}}`)
	job := BootstrapJob{OperationID: util.New(), Upgrade: true, Seed: seed}
	raw, _ := json.Marshal(job)
	bootstrap := queue.Message{Type: "hysteria.install.bootstrap", Payload: raw}
	system := PrepareInstallSystem(util.New(), provisioning.SSHConfig{}, true, nil, bootstrap)
	for _, m := range []queue.Message{bootstrap, system} {
		changed, err := EditInstallationInput(m, func(raw json.RawMessage, _ *provisioning.SSHConfig) (json.RawMessage, error) {
			var in map[string]any
			json.Unmarshal(raw, &in)
			in["allow_package_upgrade"] = false
			return json.Marshal(in)
		})
		if err != nil {
			t.Fatal(err)
		}
		var envelope map[string]any
		json.Unmarshal(changed.Payload, &envelope)
		if envelope["upgrade"] != false {
			t.Fatal("upgrade permission ignored")
		}
	}
}

func TestEditedDDNSReplacesRegistrationSelection(t *testing.T) {
	for _, typ := range []string{"hysteria.install.dns", "awg.install.dns", "masque.install.dns"} {
		raw := []byte(`{"input":{"ddns":{"provider_id":"new"}},"ddns_selection":{"provider_id":"old"}}`)
		if typ != "masque.install.dns" {
			raw = []byte(`{"state":` + string(raw) + `}`)
		}
		m, err := EditInstallationInput(queue.Message{Type: typ, Payload: raw}, func(raw json.RawMessage, _ *provisioning.SSHConfig) (json.RawMessage, error) {
			return json.RawMessage(`{"ddns":{"provider_id":"new"}}`), nil
		})
		if err != nil {
			t.Fatal(err)
		}
		var state map[string]json.RawMessage
		json.Unmarshal(m.Payload, &state)
		if value, ok := state["state"]; ok {
			json.Unmarshal(value, &state)
		}
		if string(state["ddns_selection"]) != `{"provider_id":"new"}` {
			t.Fatal(string(m.Payload))
		}
	}
}

func TestEditedAmneziaInputRebuildsConfigPreservingKeys(t *testing.T) {
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	config := model.AmneziaWGNodeConfig{ServerPrivateKey: "private", ServerPublicKey: "public", HeaderProtectionKey: key, EndpointHost: "vpn.example.com", EndpointPort: 51820, ListenPort: 51820, ServerIPv4: "10.8.1.1", ClientIPv4CIDR: "10.8.1.0/24"}
	input := awgsettings.Input{EndpointHost: "vpn.example.com", EndpointPort: 51821, ServerIPv4: "10.9.0.1", Prefix: 24, MTU: 1280, JC: 4, JMin: 40, JMax: 70, S1: 12, S2: 12, S3: 12, S4: 12, H1: "1", H2: "2", H3: "3", H4: "4", RouteMode: "all", IPv6Mode: "off"}
	raw, _ := json.Marshal(map[string]any{"state": map[string]any{"config": config, "input": map[string]any{"settings": input}}})
	m, err := EditInstallationInput(queue.Message{Type: "awg.install.launch", Payload: raw}, func(raw json.RawMessage, _ *provisioning.SSHConfig) (json.RawMessage, error) { return raw, nil })
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		State struct {
			Config model.AmneziaWGNodeConfig `json:"config"`
		} `json:"state"`
	}
	json.Unmarshal(m.Payload, &got)
	c := got.State.Config
	if c.ListenPort != 51821 || c.ClientIPv4CIDR != "10.9.0.0/24" || c.ServerPrivateKey != "private" || c.ServerPublicKey != "public" || c.HeaderProtectionKey != key {
		t.Fatal("prepared configuration differs")
	}
}

func TestUnrelatedEditPreservesDDNSAutoAndResolvedAddress(t *testing.T) {
	for _, typ := range []string{"hysteria.install.certificate", "awg.install.launch", "masque.install.certificate"} {
		raw := []byte(`{"input":{"ddns":{"ipv4":"192.0.2.1"},"node_name":"before"},"ddns_selection":{"ipv4":"auto"}}`)
		if typ != "masque.install.certificate" {
			raw = []byte(`{"state":` + string(raw) + `}`)
		}
		m := queue.Message{Type: typ, Payload: raw}
		input, _, err := InstallationInput(m)
		if err != nil || !strings.Contains(string(input), `"auto"`) {
			t.Fatal(string(input), err)
		}
		updated, err := EditInstallationInput(m, func(raw json.RawMessage, _ *provisioning.SSHConfig) (json.RawMessage, error) {
			var fields map[string]any
			json.Unmarshal(raw, &fields)
			fields["node_name"] = "after"
			return json.Marshal(fields)
		})
		if err != nil {
			t.Fatal(err)
		}
		var state map[string]json.RawMessage
		json.Unmarshal(updated.Payload, &state)
		if wrapped, ok := state["state"]; ok {
			json.Unmarshal(wrapped, &state)
		}
		if !strings.Contains(string(state["input"]), "192.0.2.1") || !strings.Contains(string(state["ddns_selection"]), "auto") {
			t.Fatal(string(updated.Payload))
		}
	}
}

func TestEditNestedReinstallationKeepsStageAndIdentity(t *testing.T) {
	inner := queue.Message{ID: util.New(), Type: "hysteria.install.certificate", Payload: []byte(`{"state":{"input":{"node_name":"before"}}}`)}
	p := Reinstallation{OperationID: util.New(), ReplacementID: util.New(), Inner: inner}
	m := p.Message(ReinstallPrefix + inner.Type)
	changed, err := EditInstallationInput(m, func(raw json.RawMessage, _ *provisioning.SSHConfig) (json.RawMessage, error) {
		return []byte(`{"node_name":"after"}`), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var result Reinstallation
	json.Unmarshal(changed.Payload, &result)
	if changed.ID != m.ID || changed.Type != m.Type || result.ReplacementID != p.ReplacementID || result.Inner.ID != inner.ID {
		t.Fatal("identity or stage changed")
	}
	raw, _, err := InstallationInput(changed)
	if err != nil || !strings.Contains(string(raw), "after") {
		t.Fatal(string(raw), err)
	}
}

func TestDDNSEditRetainsDiscoveryOnSameHost(t *testing.T) {
	for _, typ := range []string{"hysteria.install.dns", "awg.install.dns", "masque.install.dns"} {
		for _, host := range []string{"192.0.2.1", "192.0.2.2"} {
			seed := json.RawMessage(`{"input":{"ssh_host":"192.0.2.1","ddns":{"subdomain":"old","ipv4":"8.8.8.8"}},"ddns_selection":{"subdomain":"old","ipv4":"auto"}}`)
			m := queue.Message{Type: typ, Payload: seed}
			if typ != "masque.install.dns" {
				m.Payload = append(append([]byte(`{"state":`), seed...), '}')
			}
			updated, err := EditInstallationInput(m, func(raw json.RawMessage, _ *provisioning.SSHConfig) (json.RawMessage, error) {
				var input map[string]any
				json.Unmarshal(raw, &input)
				input["ssh_host"] = host
				input["ddns"] = map[string]any{"subdomain": "new", "ipv4": "auto"}
				return json.Marshal(input)
			})
			if err != nil {
				t.Fatal(err)
			}
			_, err = EditInstallationSeed(updated, func(raw json.RawMessage) (json.RawMessage, error) {
				var s struct {
					InputEdited bool `json:"input_edited"`
					Input       struct {
						DDNS struct {
							IPv4 string `json:"ipv4"`
						} `json:"ddns"`
					} `json:"input"`
				}
				if e := json.Unmarshal(raw, &s); e != nil {
					return nil, e
				}
				want := "8.8.8.8"
				if host != "192.0.2.1" {
					want = "auto"
				}
				if s.Input.DDNS.IPv4 != want || !s.InputEdited {
					t.Fatalf("%s %s: %+v", typ, host, s)
				}
				return raw, nil
			})
			if err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestSettingsDNSRefreshCheckpointsPreparedInputBeforePublishing(t *testing.T) {
	p := SettingsUpdate{OperationID: util.New(), NodeID: util.New(), RefreshNetwork: true, PreviousDDNS: &ddns.Installation{Subdomain: "original"}, Network: &provisioning.NetworkSettings{DDNS: &ddns.Installation{Subdomain: "new", IPv4: "auto"}}}
	prepared, published := 0, 0
	h := SettingsUpdateHandler{Prepare: func(_ context.Context, p *SettingsUpdate) (string, error) {
		prepared++
		p.ResolvedDDNS = &ddns.Installation{Subdomain: p.Network.DDNS.Subdomain, IPv4: "8.8.8.8"}
		return "", nil
	}, DNS: func(_ context.Context, p SettingsUpdate, _ bool) error {
		published++
		if p.ResolvedDDNS.Subdomain != "new" || p.PreviousDDNS.Subdomain != "original" {
			t.Fatal("wrong DNS plan or rollback")
		}
		return nil
	}}
	m := p.Message(SettingsDNS)
	result, err := h.Handle(context.Background(), m)
	if err != nil || prepared != 1 || published != 0 || len(result.Next) != 1 || result.Next[0].ID == m.ID {
		t.Fatal(result, err)
	}
	_, err = h.Handle(context.Background(), result.Next[0])
	if err != nil || prepared != 1 || published != 1 {
		t.Fatal(prepared, published, err)
	}
}
