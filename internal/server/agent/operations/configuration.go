package operations

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"strings"

	hy "laz/internal/common/protocol/hysteria/config"
	mq "laz/internal/common/protocol/masque/config"
	sh "laz/internal/common/protocol/shoes/config"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/common/cascade"
	hynative "laz/internal/server/agent/hysteria/native"
	"laz/internal/server/agent/operations/configview"
	"laz/internal/server/common/ddns"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
)

type Configuration struct {
	Cleanup        map[string]any `json:"cleanup,omitempty"`
	InstallationID util.UUID      `json:"installation_id,omitempty"`
	InstanceID     util.UUID      `json:"instance_id,omitempty"`
	Service        string         `json:"service,omitempty"`
	ChangedPrivate []string       `json:"changed_private,omitempty"`
	NodeID         util.UUID      `json:"node_id,omitempty"`
	Version        int            `json:"version"`
	Kind           string         `json:"kind"`
	Name           string         `json:"name"`
	Requested      map[string]any `json:"requested"`
	Before         map[string]any `json:"before,omitempty"`
	Defaults       map[string]any `json:"defaults,omitempty"`
}

func object(v any) map[string]any {
	raw, _ := json.Marshal(v)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return out
}

func DNSConfiguration(d *ddns.Installation) any {
	if d == nil {
		return nil
	}
	return map[string]any{
		"entry_id":         d.EntryID,
		"plan_id":          d.PlanID,
		"subdomain":        d.Subdomain,
		"ip_mode":          d.IPMode,
		"ipv4":             d.IPv4,
		"ipv6":             d.IPv6,
		"adopt_existing":   d.AdoptExisting,
		"expected_records": addressRecords(d.ExpectedRecords),
	}
}

func protocolSettings(proto string, raw json.RawMessage) any {
	switch proto {
	case "shoes":
		c := sh.Defaults()
		if len(raw) == 0 || json.Unmarshal(raw, &c) == nil {
			return configview.Protocol(proto, object(c))
		}
	case "hysteria2":
		c, err := hy.Decode(string(raw))
		if err == nil {
			return configview.Protocol(proto, object(c))
		}
	case "masque":
		c := mq.Defaults()
		if len(raw) == 0 || json.Unmarshal(raw, &c) == nil {
			return configview.Protocol(proto, object(c))
		}
	case "amneziawg":
		var c map[string]any
		if json.Unmarshal(raw, &c) == nil {
			return configview.Protocol(proto, c)
		}
	}
	return nil
}

func awgPrivateValues(c *model.AmneziaWGNodeConfig) map[string]any {
	return map[string]any{"i1": c.I1, "i2": c.I2, "i3": c.I3, "i4": c.I4, "i5": c.I5, "header_protection_key": c.HeaderProtectionKey}
}

func awgConfiguration(c *model.AmneziaWGNodeConfig) map[string]any {
	var countries []string
	_ = json.Unmarshal([]byte(c.BlockedCountriesJSON), &countries)
	if countries == nil {
		countries = []string{}
	}
	var timings map[string]string
	_ = json.Unmarshal([]byte(c.TimingsJSON), &timings)
	safeTimings := map[string]string{}
	for _, key := range []string{"RekeyAfterTime", "RekeyTimeout", "RejectAfterTime", "KeepaliveTimeout", "MaxHandshakeAttempts"} {
		if value, ok := timings[key]; ok {
			safeTimings[key] = value
		}
	}
	return map[string]any{
		"timings":                  safeTimings,
		"endpoint_host":            c.EndpointHost,
		"endpoint_port":            c.EndpointPort,
		"listen_port":              c.ListenPort,
		"protect_internal":         c.ProtectInternal,
		"blocked_countries":        countries,
		"outgoing_ipv6":            c.OutgoingIPv6,
		"server_ipv4":              c.ServerIPv4,
		"client_ipv4_cidr":         c.ClientIPv4CIDR,
		"first_client_ipv4":        c.FirstClientIPv4,
		"last_client_ipv4":         c.LastClientIPv4,
		"dns":                      c.DNS,
		"mtu":                      c.MTU,
		"persistent_keepalive":     c.PersistentKeepalive,
		"client_route_allowed_ips": c.ClientRouteAllowedIPs,
		"client_route_mode":        c.ClientRouteMode,
		"client_excluded_routes":   c.ClientExcludedRoutes,
		"header_protection_key":    c.HeaderProtectionKey != "",
		"content_padding_addition": c.ContentPaddingAddition,
		"random_trailers":          c.RandomTrailers,
		"disable_cookies":          c.DisableCookies,
		"jc":                       c.JC,
		"jmin":                     c.JMin,
		"jmax":                     c.JMax,
		"s1":                       c.S1,
		"s2":                       c.S2,
		"s3":                       c.S3,
		"s4":                       c.S4,
		"h1":                       c.H1,
		"h2":                       c.H2,
		"h3":                       c.H3,
		"h4":                       c.H4,
		"i1":                       c.I1 != "",
		"i2":                       c.I2 != "",
		"i3":                       c.I3 != "",
		"i4":                       c.I4 != "",
		"i5":                       c.I5 != "",
	}
}

func ProtocolConfiguration(h *model.Hysteria2NodeConfig, a *model.AmneziaWGNodeConfig, m *model.MasqueNodeConfig) map[string]any {
	switch {
	case h != nil:
		return map[string]any{
			"endpoint_host": h.EndpointHost,
			"endpoint_port": h.EndpointPort,
			"settings":      protocolSettings("hysteria2", []byte(h.SettingsJSON)),
			"file_set_id":   h.MasqueradeFileSetID,
		}
	case a != nil:
		return awgConfiguration(a)
	case m != nil:
		return map[string]any{"endpoint_host": m.EndpointHost, "outgoing_ipv6": m.OutgoingIPv6, "settings": protocolSettings("masque", []byte(m.SettingsJSON))}
	}
	return map[string]any{}
}

func installConfiguration(v *Configuration, proto string, m queue.Message) error {
	if strings.HasPrefix(m.Type, ReinstallPrefix) {
		var p Reinstallation
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			return err
		}
		v.Cleanup = map[string]any{"installation_id": p.Target.InstallationID, "name": p.Target.Node.Name, "protocol": p.Target.Node.Type, "remove_registration": false, "cleanup_stages": []string{"resources", "shared", "account"}}
		if p.Inner.Type == "" {
			return nil
		}
		return installConfiguration(v, proto, p.Inner)
	}
	if IsInstallPreparation(m.Type) {
		var p InstallSystemState
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			return err
		}
		v.Requested["allow_package_upgrade"] = p.Upgrade
		return installConfiguration(v, proto, p.Next)
	}
	raw := m.Payload
	if strings.HasSuffix(m.Type, ".bootstrap") {
		var job BootstrapJob
		if err := json.Unmarshal(raw, &job); err != nil {
			return err
		}
		raw = job.Seed
		v.Requested["allow_package_upgrade"] = job.Upgrade
		v.Requested["bootstrap_password"] = job.Access.Password != ""
		v.Requested["bootstrap_user"] = job.Access.User
	}
	var envelope struct{ State json.RawMessage }
	if len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return err
	}
	if len(envelope.State) > 0 {
		raw = envelope.State
	}
	var seed struct {
		InstallationID util.UUID `json:"installation_id"`
		InstanceID     util.UUID `json:"instance_id"`
		NodeInstanceID util.UUID `json:"node_instance_id"`
		Service        string    `json:"service_name"`
		Identity       struct {
			InstallationID util.UUID `json:"installation_id"`
			InstanceID     util.UUID `json:"node_instance_id"`
		}
		Input     json.RawMessage
		Selection *ddns.Installation `json:"ddns_selection"`
		Config    *model.AmneziaWGNodeConfig
	}
	if err := json.Unmarshal(raw, &seed); err != nil {
		return err
	}
	v.InstallationID, v.InstanceID, v.Service = seed.InstallationID, seed.InstanceID, seed.Service
	if v.InstanceID.IsZero() {
		v.InstanceID = seed.NodeInstanceID
	}
	if proto == "amneziawg" {
		v.InstanceID, v.InstallationID = seed.Identity.InstanceID, seed.Identity.InstallationID
	}
	if len(seed.Input) == 0 {
		return nil
	}
	if err := readInstallInput(v, proto, seed.Input); err != nil {
		return err
	}
	if seed.Selection != nil {
		v.Requested["ddns"] = DNSConfiguration(seed.Selection)
	}
	if proto == "amneziawg" && v.Requested["settings"] == nil && seed.Config != nil {
		v.Requested["settings"] = awgConfiguration(seed.Config)
	}
	return nil
}

// InstallationConfiguration freezes the normalized HTTP request in the initial
// reservation, before the executor prepares identities or touches the target.
func InstallationConfiguration(kind, name string, input any) (*Configuration, error) {
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	v := &Configuration{Version: 1, Kind: kind, Name: name, Requested: map[string]any{}}
	proto, _, _ := strings.Cut(kind, ".")
	return v, readInstallInput(v, proto, raw)
}

func readInstallInput(v *Configuration, proto string, input json.RawMessage) error {
	var in struct {
		User             string             `json:"bootstrap_user"`
		Password         string             `json:"bootstrap_password"`
		FileSetID        string             `json:"file_set_id"`
		Endpoint         string             `json:"endpoint_host"`
		ListenPort       int                `json:"listen_port"`
		Subnet           string             `json:"subnet"`
		Name             string             `json:"node_name"`
		SSHHost          string             `json:"ssh_host"`
		SSHPort          int                `json:"ssh_port"`
		Region           string             `json:"region"`
		UFW              bool               `json:"enable_ufw"`
		Upgrade          *bool              `json:"allow_package_upgrade"`
		Domain           string             `json:"public_domain"`
		Port             int                `json:"hysteria_port"`
		IPv6             string             `json:"outgoing_ipv6"`
		DDNS             *ddns.Installation `json:"ddns"`
		Settings         json.RawMessage    `json:"settings"`
		Version          string             `json:"install_version"`
		InstallerVersion string             `json:"installer_version"`
		Interface        string             `json:"interface_name"`
		ACMEEmail        string             `json:"acme_email"`
		MasqueradeURL    string             `json:"masquerade_url"`
		ObfsEnabled      bool               `json:"obfs_enabled"`
		ObfsType         string             `json:"obfs_type"`
		StatsListen      string             `json:"traffic_stats_listen"`
	}
	if err := json.Unmarshal(input, &in); err != nil {
		return err
	}
	if in.SSHPort == 0 {
		in.SSHPort = 22
	}
	if in.IPv6 == "" {
		in.IPv6 = "auto"
	}
	if in.Name != "" {
		v.Name = in.Name
	}
	r := v.Requested
	r["ssh_host"], r["ssh_port"], r["region"], r["enable_ufw"], r["outgoing_ipv6"], r["ddns"] = in.SSHHost, in.SSHPort, in.Region, in.UFW, in.IPv6, DNSConfiguration(in.DDNS)
	if in.Upgrade != nil {
		r["allow_package_upgrade"] = *in.Upgrade
	}
	if in.User != "" && v.Requested["bootstrap_password"] == nil {
		r["bootstrap_user"] = in.User
		r["bootstrap_password"] = in.Password != ""
	}
	v.Defaults = configview.InstallationDefaults()
	r["settings"] = protocolSettings(proto, in.Settings)
	if proto == "amneziawg" {
		v.Defaults["settings"] = configview.AmneziaDefaults()
		if in.InstallerVersion != "" {
			r["installer_version"] = in.InstallerVersion
			v.Defaults["installer_version"] = in.InstallerVersion
		}
		if in.Interface != "" {
			r["interface_name"] = in.Interface
			v.Defaults["interface_name"] = "awg0"
		}
		if r["settings"] == nil {
			r["endpoint_host"], r["endpoint_port"], r["subnet"] = in.Endpoint, in.ListenPort, in.Subnet
		}
	}
	if proto != "amneziawg" {
		r["endpoint_host"] = in.Domain
		v.Defaults["settings"] = protocolSettings(proto, nil)
	}
	if proto == "shoes" {
		settings := sh.Defaults()
		if len(in.Settings) > 0 {
			if err := json.Unmarshal(in.Settings, &settings); err != nil {
				return err
			}
		}
		r["endpoint_port"] = settings.Port
		v.Defaults["endpoint_port"] = sh.Defaults().Port
	}
	if proto == "hysteria2" {
		if in.Version != "" {
			r["install_version"] = in.Version
			v.Defaults["install_version"] = hynative.Release
		}
		if in.ACMEEmail != "" {
			r["acme_email"] = in.ACMEEmail
		}
		if in.StatsListen != "" {
			r["traffic_stats_listen"] = in.StatsListen
			v.Defaults["traffic_stats_listen"] = "127.0.0.1:25413"
		}
		if len(in.Settings) == 0 || string(in.Settings) == "null" {
			r["obfs_enabled"] = in.ObfsEnabled
			r["obfs_type"] = in.ObfsType
			r["masquerade_url_set"] = in.MasqueradeURL != ""
		}
		if in.FileSetID != "" {
			r["file_set_id"] = in.FileSetID
		}
		r["endpoint_port"] = in.Port
		v.Defaults["endpoint_port"] = 443
	}
	return nil
}

// ConfigurationForMessage reads only the admitted execution input. No current
// node data or historical checkpoint is consulted when displaying a record.
func ConfigurationForMessage(kind, name string, m queue.Message) (*Configuration, error) {
	m, err := MarkerSource(m)
	if err != nil {
		return nil, err
	}
	v := &Configuration{Version: 1, Kind: kind, Name: name, Requested: map[string]any{}}
	r := v.Requested
	proto, _, _ := strings.Cut(kind, ".")
	switch {
	case proto == "cascade" && (kind == "cascade.update" || kind == "cascade.reinstall"):
		var p CascadeUpdate
		if err = json.Unmarshal(m.Payload, &p); err != nil {
			return nil, err
		}
		v.Name = p.Name
		r["cascade_id"], r["node_id"], r["exit_node_id"], r["link_id"], r["name"], r["policy"] = p.CascadeID, p.NodeID, p.Plan.Link.ExitNodeID, p.Plan.Link.ID, p.Plan.Membership.Name, p.Plan.Membership.Policy
		r["detach"], r["rotate"], r["remove_link"] = p.Detach, p.Rotate, p.RemoveLink
		if p.Previous != nil {
			v.Before = map[string]any{"cascade_id": p.Previous.ID, "node_id": p.Previous.NodeID, "detach": false, "rotate": false, "remove_link": false, "link_id": p.Previous.LinkID, "policy": p.Previous.Policy, "name": p.Previous.Name}
		}
	case kind == FirewallTransitReconcile:
		r["reconcile_transit"] = true
	case kind == "agent.settings":
		var p model.PendingAgentSettings
		if err = json.Unmarshal(m.Payload, &p); err != nil {
			return nil, err
		}
		v.Requested = agentConfiguration(p)
		if p.Previous != nil {
			p.Settings = p.Previous
			v.Before = agentConfiguration(p)
		}
	case strings.HasSuffix(kind, ".install") || strings.HasSuffix(kind, ".reinstall"):
		if err = installConfiguration(v, proto, m); err != nil {
			return nil, err
		}
	case strings.HasSuffix(kind, ".update") || kind == "node.resume":
		var p SettingsUpdate
		if err = json.Unmarshal(m.Payload, &p); err != nil {
			return nil, err
		}
		if p.Hysteria != nil && p.PreviousHysteria != nil {
			previous, e := hy.Decode(p.PreviousHysteria.SettingsJSON)
			current, f := hy.Decode(p.Hysteria.SettingsJSON)
			if e == nil && f == nil {
				v.ChangedPrivate = configview.ChangedPrivate("hysteria2", object(previous), object(current))
			}
		}
		if p.Shoes != nil && p.PreviousShoes != nil {
			var before, after sh.Settings
			if json.Unmarshal([]byte(p.PreviousShoes.SettingsJSON), &before) == nil && json.Unmarshal([]byte(p.Shoes.SettingsJSON), &after) == nil {
				v.ChangedPrivate = configview.ChangedPrivate("shoes", object(before), object(after))
			}
		}
		if p.Amnezia != nil && p.PreviousAmnezia != nil {
			v.ChangedPrivate = configview.ChangedPrivate("amneziawg", awgPrivateValues(p.PreviousAmnezia), awgPrivateValues(p.Amnezia))
		}
		v.Before = p.evidence(true)
		r = p.evidence(false)
		v.Requested = r
		if p.TemporarySSHIP != "" {
			r["ssh_host"] = p.TemporarySSHIP
		}
		if p.Network != nil {
			r["network"] = map[string]any{"outgoing_ipv6": p.Network.OutgoingIPv6, "ddns": DNSConfiguration(p.Network.DDNS)}
		}
		if p.PreviousNetwork != nil {
			v.Before["network"] = map[string]any{"outgoing_ipv6": p.PreviousNetwork.OutgoingIPv6, "ddns": DNSConfiguration(p.PreviousNetwork.DDNS)}
		} else if p.PreviousDDNS != nil {
			v.Before["network"] = map[string]any{"ddns": DNSConfiguration(p.PreviousDDNS)}
		}
		if len(p.Related) > 0 {
			related := map[string]any{}
			before := map[string]any{}
			for _, c := range p.Related {
				related[c.CascadeID.String()] = map[string]any{"name": c.Name, "policy": c.Plan.Membership.Policy, "link_id": c.Plan.Link.ID, "exit_node_id": c.Plan.Link.ExitNodeID}
				if c.Previous != nil {
					before[c.CascadeID.String()] = map[string]any{"name": c.Previous.Name, "policy": c.Previous.Policy, "link_id": c.Previous.LinkID}
				}
			}
			r["cascades"] = related
			v.Before["cascades"] = before
		}
		if a := p.PreviousAddresses; a != nil {
			v.Before["addresses"] = map[string]any{"endpoint": a.Endpoint, "ip_mode": a.IPMode, "ipv4": a.IPv4, "ipv6": a.IPv6}
		}
		if a := p.AddressChange; a != nil {
			r["addresses"] = map[string]any{"ip_mode": a.IPMode, "ipv4": a.IPv4, "ipv6": a.IPv6, "endpoint": a.Endpoint}
		}
	case kind == "release.vps" || kind == "release.lazgate":
		var p ReleaseUpdate
		if err = json.Unmarshal(m.Payload, &p); err != nil {
			return nil, err
		}
		r["host_id"], r["node_ids"], r["architecture"], r["panel_version"], r["co_located"], r["ufw_mode"] = p.Plan.Inventory.HostID, p.Plan.NodeIDs, p.Plan.Inventory.Architecture, p.PanelVersion, p.CoLocated, p.Plan.Inventory.UFWMode
		r["panel_operation"], r["executor_version"], r["ceiling"], r["activate_ufw"] = p.PanelOperation, p.ExecutorVersion, p.Ceiling, p.Plan.Firewall != nil
		paths := []map[string]any{}
		for _, entry := range p.Plan.NetworkPaths {
			paths = append(paths, map[string]any{"component": entry.Component, "direction": entry.Direction, "transport": entry.Transport, "port": entry.Port, "family": entry.Family, "source": entry.Source, "destination": entry.Destination, "disposition": entry.Disposition})
		}
		r["network_paths"] = paths
		items := make([]map[string]any, 0, len(p.Plan.Components))
		for _, c := range p.Plan.Components {
			items = append(items, map[string]any{"component": c.Installed.Component, "installation_id": c.Installed.InstallationID, "from": c.Installed.Version, "target": c.Target.Version, "stops": c.Stops})
		}
		r["components"] = items
		r["release_version"] = p.Plan.Release.Version
		r["started_at"] = p.StartedAt
		r["order"] = p.Plan.Order
	case kind == "vpn.cleanup" || kind == "hysteria2.uninstall" || kind == "vpn.cleanup.adopt":
		var p struct {
			Removal json.RawMessage `json:"removal"`
			State   struct {
				Node           model.Node
				Instance       model.NodeInstance
				InstallationID util.UUID `json:"installation_id"`
				ServiceName    string    `json:"service_name"`
			}
		}
		if err = json.Unmarshal(m.Payload, &p); err != nil {
			return nil, err
		}
		r["target"], r["service_name"], r["installation_id"] = "VPS", p.State.ServiceName, p.State.InstallationID
		if kind != "vpn.cleanup.adopt" {
			r["cleanup_stages"] = []string{"resources", "shared", "account"}
			r["remove_registration"] = len(p.Removal) > 0 && string(p.Removal) != "null"
		}
		v.Before = map[string]any{"node_name": p.State.Node.Name, "protocol": p.State.Node.Type, "ssh_host": p.State.Instance.Host, "ssh_port": p.State.Instance.SSHPort, "region": p.State.Node.Region}
	default:
		return nil, nil
	}
	return v, nil
}

func agentConfiguration(p model.PendingAgentSettings) map[string]any {
	t := p.Settings.GetTelemetry()
	return map[string]any{
		"installation_id":             p.InstallationID,
		"revision":                    p.Settings.GetRevision(),
		"retention_days":              t.GetRetentionDays(),
		"collection_interval_seconds": t.GetCollectionIntervalSeconds(),
		"heartbeat_interval_seconds":  t.GetHeartbeatIntervalSeconds(),
	}
}

type ConfigurationStore interface {
	GetDDNS(context.Context, util.UUID) (ddns.Entry, error)
	GetDDNSPlan(context.Context, util.UUID) (ddns.Plan, error)
	CascadeState(context.Context) (cascade.State, error)
	GetNode(util.UUID) (model.Node, error)
	GetAmneziaWGNodeConfig(util.UUID) (model.AmneziaWGNodeConfig, error)
	GetMasqueNodeConfig(util.UUID) (model.MasqueNodeConfig, error)
	GetHysteria2NodeConfig(util.UUID) (model.Hysteria2NodeConfig, error)
}

func (v *Configuration) ResolveReferences(ctx context.Context, st ConfigurationStore) error {
	if st == nil {
		return nil
	}
	// Resolve old memberships against the links they actually referenced.
	var memberships []map[string]any
	if _, ok := v.Before["link_id"].(util.UUID); ok {
		memberships = append(memberships, v.Before)
	}
	related, _ := v.Before["cascades"].(map[string]any)
	for _, value := range related {
		if member, ok := value.(map[string]any); ok {
			memberships = append(memberships, member)
		}
	}
	if len(memberships) > 0 {
		state, err := st.CascadeState(ctx)
		if err != nil {
			return err
		}
		exits := make(map[util.UUID]util.UUID, len(state.Links))
		for _, link := range state.Links {
			exits[link.ID] = link.ExitNodeID
		}
		for _, member := range memberships {
			link, _ := member["link_id"].(util.UUID)
			if exit, ok := exits[link]; ok {
				member["exit_node_id"] = exit
			}
		}
	}
	if strings.HasPrefix(v.Kind, "cascade.") {
		for _, part := range []map[string]any{v.Before, v.Requested} {
			for _, key := range []string{"node_id", "exit_node_id"} {
				id, ok := part[key].(util.UUID)
				if !ok || id.IsZero() {
					continue
				}
				n, err := st.GetNode(id)
				if errors.Is(err, storageerrors.ErrNotFound) {
					continue
				}
				if err != nil {
					return err
				}
				part[strings.TrimSuffix(key, "_id")+"_name"] = n.Name
			}
		}
	}
	for _, values := range []map[string]any{v.Before, v.Requested} {
		net, _ := values["network"].(map[string]any)
		for _, source := range []any{net["ddns"], values["ddns"]} {
			d, ok := source.(map[string]any)
			if !ok {
				continue
			}
			id, _ := d["entry_id"].(util.UUID)
			if id.IsZero() {
				continue
			}
			e, err := st.GetDDNS(ctx, id)
			if errors.Is(err, ddns.ErrNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			d["entry_name"], d["zone"], d["provider"] = e.Name, e.Zone(), e.Provider
			planID, _ := d["plan_id"].(util.UUID)
			if !planID.IsZero() {
				plan, err := st.GetDDNSPlan(ctx, planID)
				if errors.Is(err, ddns.ErrPlanChanged) {
					continue
				}
				if err != nil {
					return err
				}
				d["plan"] = map[string]any{"name": plan.Name, "initial": addressRecords(plan.Initial), "desired": addressRecords(plan.Desired), "accepted": plan.Accepted}
			}
		}
	}
	if v.Cleanup != nil || v.Kind == "vpn.cleanup" || v.Kind == "hysteria2.uninstall" || strings.HasPrefix(v.Kind, "release.") {
		nodes, _ := v.Requested["node_ids"].([]util.UUID)
		if len(nodes) == 0 && !v.NodeID.IsZero() {
			nodes = []util.UUID{v.NodeID}
		}
		configurations := map[string]any{}
		for _, id := range nodes {
			node, err := st.GetNode(id)
			if errors.Is(err, storageerrors.ErrNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			var config map[string]any
			switch node.Type {
			case model.NodeTypeNativeShoes:
				c, e := st.GetHysteria2NodeConfig(id)
				err = e
				config = ShoesConfiguration(c)
			case model.NodeTypeNativeHy2:
				c, e := st.GetHysteria2NodeConfig(id)
				err = e
				config = ProtocolConfiguration(&c, nil, nil)
			case model.NodeTypeNativeAmneziaWG:
				c, e := st.GetAmneziaWGNodeConfig(id)
				err = e
				config = ProtocolConfiguration(nil, &c, nil)
			case model.NodeTypeNativeMasque:
				c, e := st.GetMasqueNodeConfig(id)
				err = e
				config = ProtocolConfiguration(nil, nil, &c)
			}
			if err != nil && !errors.Is(err, storageerrors.ErrNotFound) {
				return err
			}
			if err != nil {
				config = nil
			}
			configurations[id.String()] = map[string]any{"name": node.Name, "protocol": node.Type, "configuration": config}
		}
		if len(configurations) > 0 {
			if v.Cleanup != nil {
				v.Cleanup["servers"] = configurations
			} else if v.Before != nil {
				v.Before["servers"] = configurations
			} else {
				v.Requested["servers"] = configurations
			}
		}
	}
	return nil
}

func addressRecords(input []ddns.Record) []map[string]string {
	records := make([]map[string]string, 0, len(input))
	for _, r := range input {
		if ip, err := netip.ParseAddr(r.Value); err == nil {
			if r.Type == "A" && ip.Is4() || r.Type == "AAAA" && ip.Is6() {
				records = append(records, map[string]string{"type": r.Type, "value": ip.String()})
			}
		}
	}
	return records
}

// Use an explicit allowlist here. Native ACL, outbound definitions, website
// content, headers and credentials must never be copied into the journal.
func (p SettingsUpdate) evidence(before bool) map[string]any {
	c := p.Shoes
	if before {
		c = p.PreviousShoes
	}
	if c == nil {
		if before {
			return ProtocolConfiguration(p.PreviousHysteria, p.PreviousAmnezia, p.PreviousMasque)
		}
		return ProtocolConfiguration(p.Hysteria, p.Amnezia, p.Masque)
	}
	return ShoesConfiguration(*c)
}

func ShoesConfiguration(c model.Hysteria2NodeConfig) map[string]any {
	out := map[string]any{"endpoint_host": c.EndpointHost, "endpoint_port": c.EndpointPort, "obfs_enabled": c.ObfsEnabled, "outgoing_ipv6": c.UseIPv6}
	out["settings"] = protocolSettings("shoes", []byte(c.SettingsJSON))
	return out
}
