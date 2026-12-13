package subscriptions

import (
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"

	masqueconfig "laz/internal/common/protocol/masque/config"
	"laz/internal/common/util"
	nativeawg "laz/internal/server/agent/amnezia/config"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
)

// CompatibilityError contains only a static, safe explanation for users.
type CompatibilityError string

func (e CompatibilityError) Error() string { return string(e) }
func ExportErrorMessage(err error) string {
	var compatibility CompatibilityError
	if errors.As(err, &compatibility) {
		return string(compatibility)
	}
	return "Server configuration is unavailable or incompatible"
}

// Representation describes an existing exporter, never a new VPN identity.
type Representation struct {
	ID                string           `json:"id"`
	Client            string           `json:"client"`
	Name              string           `json:"name"`
	Kind              model.ConfigKind `json:"kind"`
	Routing           bool             `json:"routing"`
	Subscription      bool             `json:"subscription"`
	QR                bool             `json:"qr"`
	Download          bool             `json:"download"`
	UnavailableReason string           `json:"unavailable_reason,omitempty"`
	Notice            string           `json:"notice,omitempty"`
	ImportScheme      string           `json:"import_scheme,omitempty"`
	Group             *Representation  `json:"group,omitempty"`
}

type Export struct {
	document           any
	deferSerialization bool
	ProfileMeta        ProfileMeta `json:"-"`
	Representation
	ConnectionID    util.UUID `json:"connection_id"`
	Name            string    `json:"name"`
	ContentType     string    `json:"content_type"`
	Body            string    `json:"body"`
	SubscriptionURL string    `json:"subscription_url,omitempty"`
	ImportURL       string    `json:"import_url,omitempty"`
}

// ExportStore deliberately loads only one connection's materials for an export.
type ExportStore interface {
	GroupStore
	CascadeExitRegion(util.UUID) (string, error)
	GetClientProfile(client, slug string) (model.ClientProfile, error)
	GetRepresentationSettings(util.UUID) (model.RepresentationSettings, error)
	GetConnection(util.UUID) (model.Connection, error)
	GetUser(util.UUID) (model.User, error)
	GetNode(util.UUID) (model.Node, error)
	GetHysteria2NodeConfig(util.UUID) (model.Hysteria2NodeConfig, error)
	GetHysteria2ConnectionMaterial(util.UUID) (model.Hysteria2ConnectionMaterial, error)
	GetAmneziaWGNodeConfig(util.UUID) (model.AmneziaWGNodeConfig, error)
	GetAmneziaWGConnectionMaterial(util.UUID) (model.AmneziaWGConnectionMaterial, error)
	GetMasqueNodeConfig(util.UUID) (model.MasqueNodeConfig, error)
	GetMasqueConnectionMaterial(util.UUID) (model.MasqueConnectionMaterial, error)
	AppleRepresentationData(util.UUID) (model.AppleRepresentationData, error)
}

type Exporter struct{ store ExportStore }

func NewExporter(store ExportStore) *Exporter { return &Exporter{store: store} }

func (s *Exporter) context(userID, connectionID util.UUID) (model.Connection, model.Node, error) {
	c, err := s.store.GetConnection(connectionID)
	if err != nil {
		return c, model.Node{}, err
	}
	if c.UserID != userID || c.DesiredStatus != model.ConnectionStatusActive {
		return c, model.Node{}, CompatibilityError("connection is unavailable")
	}
	u, err := s.store.GetUser(userID)
	if err != nil {
		return c, model.Node{}, err
	}
	if u.Status != model.UserStatusActive {
		return c, model.Node{}, CompatibilityError("user is not active")
	}
	n, err := s.store.GetNode(c.NodeID)
	if err != nil {
		return c, n, err
	}
	if n.Status == model.StatusDeleted {
		return c, n, CompatibilityError("server is unavailable")
	}
	return c, n, nil
}

func Representations(protocol model.Protocol, masqueSettings string) ([]Representation, error) {
	switch protocol {
	case model.ProtocolHysteria2:
		return []Representation{
			{ID: "happ-subscription", Client: "happ", Name: "Happ", Kind: model.ConfigHy2URI, Routing: true, Subscription: true, QR: true, ImportScheme: "happ"},
			{ID: "hiddify-subscription", Client: "hiddify", Name: "Hiddify", Kind: model.ConfigHy2URI, Subscription: true, QR: true, Download: true, ImportScheme: "hiddify", Notice: "The subscription keeps your connection settings up to date. Choose routing and DNS settings in the application."},
			{ID: "sing-box-config", Client: "sing-box", Name: "sing-box", Kind: model.ConfigSingBoxJSON, Routing: true, Subscription: true, QR: true, Download: true, ImportScheme: "sing-box", Notice: "For sing-box 1.12.0. Copy the subscription link and add it as a remote profile in the application."},
			{ID: "v2box-config", Client: "v2box", Name: "V2Box", Kind: model.ConfigXrayJSON, Routing: true, Subscription: true, QR: true, Download: true, ImportScheme: "v2box", Notice: "On macOS and iOS, use V2Box 10.2.0 or later. Open the subscription in the application to add the connection and selected routing profile."},
			clashMiRepresentation(), karingRepresentation(),
			{ID: "hy2-uri", Client: "hysteria", Name: "Hysteria URI", Kind: model.ConfigHy2URI, QR: true, Download: true},
		}, nil
	case model.ProtocolAmneziaWG:
		return []Representation{
			{ID: "amnezia-vpn", Client: "amnezia", Name: "AmneziaVPN", Kind: model.ConfigAmneziaVPN, QR: true, Download: true, ImportScheme: "vpn", Notice: "Import a .vpn file or scan its QR codes in AmneziaVPN."},
			{ID: "amnezia-native-conf", Client: "amnezia", Name: "AmneziaVPN", Kind: model.ConfigAmneziaConf, Download: true, Notice: "Import a .conf file in AmneziaWG or on a compatible device."},
			hiddifyAWGRepresentation(), clashMiRepresentation(), karingRepresentation(),
		}, nil
	case model.ProtocolMasque:
		settings, err := masqueconfig.Decode([]byte(masqueSettings))
		if err != nil {
			return nil, CompatibilityError("Invalid MASQUE server settings")
		}
		result := []Representation{}
		if settings.TCP.Enabled && settings.UDP.Enabled {
			result = append(result, Representation{ID: "apple-relay", Client: "apple-relay", Name: "Apple Network Relay", Kind: model.ConfigAppleRelay, Routing: true, Download: true, Notice: "Use iOS, iPadOS or macOS 26 or later to switch between installed profiles. Select one profile at a time. Telegram and Social AI match domains only; use All for connections made directly to IP addresses."})
		}
		if settings.AuthMode == masqueconfig.Basic {
			for _, l := range settings.Listeners {
				transport := "HTTP/3"
				if l.Transport == masqueconfig.HTTP2 {
					transport = "HTTP/2"
				}
				result = append(result, Representation{ID: "masque-" + string(l.Transport) + "-" + strconv.Itoa(l.Port), Client: "masque-json", Name: fmt.Sprintf("MASQUE JSON · %s · %d", transport, l.Port), Kind: model.ConfigMasqueJSON, Download: true})
			}
		}
		if len(result) == 0 {
			return nil, CompatibilityError("Apple Network Relay requires TCP and UDP; MASQUE JSON requires Basic authentication")
		}
		return result, nil
	default:
		return nil, CompatibilityError("unsupported protocol")
	}
}

// Compatibility belongs to the target client: a native URI can carry Gecko,
// while Gecko support in Happ has not been verified.
func hysteriaCompatibility(representation string, enabled bool, obfs string) error {
	adapter, _ := clientAdapters[representation].(hysteriaAdapter)
	if adapter == nil {
		return CompatibilityError("representation is incompatible with this connection")
	}
	return adapter.Compatible(enabled, obfs)
}

func (s *Exporter) Build(userID, connectionID util.UUID, representation, profile string) (Export, error) {
	c, node, err := s.context(userID, connectionID)
	if err != nil {
		return Export{}, err
	}
	return s.build(c, node, representation, profile, nil, false)
}

func (s *Exporter) build(c model.Connection, node model.Node, representation, profile string, profiles map[string]model.ClientProfile, grouped bool) (Export, error) {
	var err error
	var mc model.MasqueNodeConfig
	if c.Protocol == model.ProtocolMasque {
		mc, err = s.store.GetMasqueNodeConfig(c.NodeID)
		if err != nil {
			return Export{}, err
		}
	}
	choices, err := Representations(c.Protocol, mc.SettingsJSON)
	if err != nil {
		return Export{}, err
	}
	var choice Representation
	for _, r := range choices {
		if r.ID == representation {
			choice = r
			break
		}
	}
	if choice.ID == "" {
		if c.Protocol == model.ProtocolMasque {
			settings, e := masqueconfig.Decode([]byte(mc.SettingsJSON))
			if e == nil {
				if representation == "apple-relay" && (!settings.TCP.Enabled || !settings.UDP.Enabled) {
					return Export{}, CompatibilityError("Apple Network Relay requires both TCP and UDP")
				}
				if strings.HasPrefix(representation, "masque-") && settings.AuthMode != masqueconfig.Basic {
					return Export{}, CompatibilityError("MASQUE JSON requires Basic authentication")
				}
				if strings.HasPrefix(representation, "masque-") {
					return Export{}, CompatibilityError("The selected MASQUE listener is unavailable")
				}
			}
		}
		return Export{}, CompatibilityError("representation is incompatible with this connection")
	}
	if profile != "" && !choice.Routing {
		return Export{}, CompatibilityError("this representation cannot express routing profiles")
	}
	exitRegion, err := s.store.CascadeExitRegion(node.ID)
	if err != nil {
		return Export{}, err
	}
	result := Export{Representation: choice, ConnectionID: c.ID, Name: ConfigName(node, c.Name, exitRegion), ContentType: "text/plain; charset=utf-8", deferSerialization: grouped}
	var selectedProfile model.ClientProfile
	if choice.Routing {
		if profile == "" {
			profile = "all"
		}
		key := choice.Client + "/" + profile
		p, loaded := profiles[key]
		var e error
		if !loaded {
			p, e = s.store.GetClientProfile(choice.Client, profile)
		}
		if e != nil {
			if errors.Is(e, storageerrors.ErrNotFound) {
				return Export{}, CompatibilityError("routing profile is unavailable for this representation")
			}
			return Export{}, e
		}
		if p.Client != choice.Client || p.Status != model.StatusActive {
			return Export{}, CompatibilityError("routing profile is unavailable for this representation")
		}
		selectedProfile = p
		if profiles != nil {
			profiles[key] = p
		}
	}

	switch c.Protocol {
	case model.ProtocolHysteria2:
		config, e := s.store.GetHysteria2NodeConfig(c.NodeID)
		if e != nil {
			return Export{}, e
		}
		if e = hysteriaCompatibility(choice.ID, config.ObfsEnabled, config.ObfsType); e != nil {
			return Export{}, e
		}
		material, e := s.store.GetHysteria2ConnectionMaterial(c.ID)
		if e != nil {
			return Export{}, e
		}
		if material.Password == "" {
			return Export{}, CompatibilityError("Hysteria credentials are missing")
		}
		adapter, _ := clientAdapters[choice.ID].(hysteriaAdapter)
		if adapter == nil {
			return Export{}, CompatibilityError("representation is incompatible with this connection")
		}
		if grouped && choice.Client == "hiddify" {
			vpn, e := hysteriaSingBoxOutbound(config, c.ID, material.Password)
			if e != nil {
				return Export{}, e
			}
			result.document = vpn
		} else if err = adapter.Build(&result, config, c.ID, material.Password, selectedProfile); err != nil {
			return Export{}, err
		}
	case model.ProtocolAmneziaWG:
		config, e := s.store.GetAmneziaWGNodeConfig(c.NodeID)
		if e != nil {
			return Export{}, e
		}
		if e = amneziaCompatibility(choice.Client, amneziaSettings(config)); e != nil {
			return Export{}, e
		}
		if grouped && choice.Client == "clash-mi" && !allowedDestination(splitConfigList(nativeawg.DefaultString(config.ClientRouteAllowedIPs, nativeawg.DefaultClientRouteAllowedIPs)), netip.MustParseAddr("1.1.1.1")) {
			return Export{}, CompatibilityError("Combined Clash Mi subscriptions require access to DNS 1.1.1.1 through every server; use individual connections")
		}
		material, e := s.store.GetAmneziaWGConnectionMaterial(c.ID)
		if e != nil {
			return Export{}, e
		}
		if material.ClientPrivateKey == "" || material.PresharedKey == "" {
			return Export{}, CompatibilityError("Amnezia credentials are missing")
		}
		if adapter, ok := clientAdapters[choice.ID].(amneziaAdapter); ok {
			err = adapter.BuildAmnezia(&result, config, material, selectedProfile)
		} else {
			result.Body, err = RenderClientConf(config, material)
			if err == nil && choice.Kind == model.ConfigAmneziaVPN {
				result.Body, err = RenderVPNURL(result.Name, result.Body)
				result.ImportURL = result.Body
			}
		}
	case model.ProtocolMasque:
		material, e := s.store.GetMasqueConnectionMaterial(c.ID)
		if e != nil {
			return Export{}, e
		}
		var data model.AppleRepresentationData
		if representation == "apple-relay" {
			data, e = s.store.AppleRepresentationData(c.ID)
			if e != nil {
				return Export{}, e
			}
		}
		if representation == "apple-relay" {
			result.Name += " · " + selectedProfile.Name
		}
		configs, e := MasqueRepresentation(mc, material, result.Name, data, representation, selectedProfile)
		if e != nil {
			return Export{}, e
		}
		for _, config := range configs {
			if config.Slug == representation {
				result.Body, result.ContentType = config.Config, config.ContentType
				break
			}
		}
	}
	if err != nil {
		return Export{}, err
	}
	if strings.TrimSpace(result.Body) == "" && result.document == nil {
		return Export{}, storageerrors.ErrNotFound
	}
	return result, nil
}

func (s *Exporter) Catalog(nodeID util.UUID) ([]Representation, error) {
	settings, err := s.store.GetRepresentationSettings(nodeID)
	if err != nil {
		return nil, err
	}
	choices, err := Representations(settings.Protocol, settings.MasqueSettings)
	if err != nil {
		return choices, err
	}
	available := make([]Representation, 0, len(choices))
	for _, choice := range choices {
		err = nil
		switch settings.Protocol {
		case model.ProtocolHysteria2:
			err = hysteriaCompatibility(choice.ID, settings.ObfsEnabled, settings.ObfsType)
		case model.ProtocolAmneziaWG:
			err = amneziaCompatibility(choice.Client, settings.Amnezia)
		}
		if SupportsGroup(GroupRepresentationID(choice.ID)) {
			group := choice
			group.ID = GroupRepresentationID(choice.ID)
			group.Download = false
			if group.Client == "hiddify" {
				group.Kind = model.ConfigSingBoxJSON
			}
			choice.Group = &group
		}
		if err == nil {
			available = append(available, choice)
		} else if choice.Client == "clash-mi" || choice.Client == "karing" || choice.Client == "hiddify" {
			choice.UnavailableReason = ExportErrorMessage(err)
			available = append(available, choice)
		}
	}
	if len(available) == 0 {
		return nil, err
	}
	return available, nil
}

func clashMiRepresentation() Representation {
	return Representation{ID: "clash-mi-config", Client: "clash-mi", Name: "Clash Mi", Kind: model.ConfigMihomoYAML, Routing: true, Subscription: true, QR: true, Download: true, ImportScheme: "clashmi", Notice: "Use Clash Mi 1.0.33.1905 or later. Select Rule mode to use the selected routing profile. AmneziaWG connections can access only the addresses and IP versions allowed by the server settings."}
}
func karingRepresentation() Representation {
	return Representation{ID: "karing-config", Client: "karing", Name: "Karing", Kind: model.ConfigSingBoxJSON, Routing: true, Subscription: true, QR: true, Download: true, ImportScheme: "karing", Notice: "Use Karing 1.2.26.2934 or later. Keep provider rules when importing, enable this subscription’s rules and select Rule mode. Configure DNS in Karing. AmneziaWG connections remain limited by the server settings."}
}
