package amneziasettings

import (
	"encoding/json"
	"fmt"
	awgconfig "laz/internal/common/protocol/amnezia/config"

	amneziaproto "laz/generated/nodeproto/amnezia"
	"laz/internal/common/protocol"
	nativeawg "laz/internal/server/agent/amnezia/config"
	"laz/internal/server/common/model"
)

func EditServerConfig(config model.AmneziaWGNodeConfig) (*amneziaproto.EditServerConfig, error) {
	if err := nativeawg.ValidateNodeConfig(config); err != nil {
		return nil, err
	}
	if config.ConfigVersionMS <= 0 {
		return nil, fmt.Errorf("amneziawg config version must be greater than zero")
	}
	ipv6Address := ""
	if config.OutgoingIPv6 {
		ip, err := awgconfig.TunnelIPv6(config.NodeID, config.ServerIPv4)
		if err != nil {
			return nil, err
		}
		ipv6Address = ip.String() + "/64"
	}
	var timings map[string]string
	countries := []string{}
	if config.BlockedCountriesJSON != "" {
		if err := json.Unmarshal([]byte(config.BlockedCountriesJSON), &countries); err != nil {
			return nil, err
		}
	}
	if config.TimingsJSON != "" {
		if err := json.Unmarshal([]byte(config.TimingsJSON), &timings); err != nil {
			return nil, err
		}
	}
	return &amneziaproto.EditServerConfig{
		NodeId:   protocol.ToProtoUUID(config.NodeID),
		Revision: uint64(config.ConfigVersionMS),
		ServerConfig: &amneziaproto.ServerConfig{
			Ipv6Address:      ipv6Address,
			ProtectInternal:  config.ProtectInternal,
			BlockedCountries: countries,
			Jc:               uint32(config.JC), Jmin: uint32(config.JMin), Jmax: uint32(config.JMax),
			S1: uint32(config.S1), S2: uint32(config.S2), S3: uint32(config.S3), S4: uint32(config.S4),
			H1: config.H1, H2: config.H2, H3: config.H3, H4: config.H4,
			I1: config.I1, I2: config.I2, I3: config.I3, I4: config.I4, I5: config.I5,
			ServerPrivateKey:       config.ServerPrivateKey,
			HeaderProtectionKey:    config.HeaderProtectionKey,
			ContentPaddingAddition: config.ContentPaddingAddition,
			ServerIpv4:             config.ServerIPv4,
			ClientIpv4Cidr:         config.ClientIPv4CIDR,
			ListenPort:             uint32(config.ListenPort),
			Mtu:                    uint32(nativeawg.DefaultInt(config.MTU, nativeawg.DefaultMTU)),
			Timings:                timings, RandomTrailers: config.RandomTrailers, DisableCookies: config.DisableCookies,
		},
	}, nil
}
