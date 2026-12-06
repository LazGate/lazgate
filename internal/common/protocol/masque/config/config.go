package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"

	"laz/internal/common/util"
)

const DefaultAuthorizationAddress = "127.0.0.1:28266"
const DefaultAuthorizationURL = "http://" + DefaultAuthorizationAddress + "/authorize"

type AuthMode string

const (
	Basic             AuthMode = "basic"
	ClientCertificate AuthMode = "client_cert"
)

type Transport string

const (
	HTTP3 Transport = "http3"
	HTTP2 Transport = "http2"
)

type Listener struct {
	Transport Transport `json:"transport"`
	Port      int       `json:"port"`
}

// Config contains only user-controlled protocol settings. Local integration
// endpoints, TLS paths and the resolved IPv6 policy are supplied separately.
type Config struct {
	AuthMode        AuthMode      `json:"auth_mode"`
	Listeners       []Listener    `json:"listeners"`
	ProtectInternal bool          `json:"protect_internal"`
	TCP             Proxy         `json:"tcp"`
	UDP             Proxy         `json:"udp"`
	IP              IP            `json:"ip"`
	Limits          Limits        `json:"limits"`
	QUIC            QUIC          `json:"quic"`
	HTTP2           HTTP2Settings `json:"http2"`
}

type Proxy struct {
	Enabled               bool `json:"enabled" toml:"enabled"`
	ConnectTimeoutSeconds int  `json:"connect_timeout_secs" toml:"connect_timeout_secs"`
}

type IP struct {
	Enabled  bool   `json:"enabled"`
	IPv4Pool string `json:"ipv4_pool"`
	IPv6Pool string `json:"ipv6_pool"`
	MTU      int    `json:"mtu"`
	Offload  bool   `json:"offload"`
}

type Limits struct {
	IdleTimeoutSeconds      int `json:"idle_timeout_secs" toml:"idle_timeout_secs"`
	MaxConnections          int `json:"max_connections" toml:"max_connections"`
	MaxConnectionsPerIP     int `json:"max_connections_per_ip" toml:"max_connections_per_ip"`
	MaxPendingAuthPerIP     int `json:"max_pending_auth_per_ip" toml:"max_pending_auth_per_ip"`
	MaxTunnelsPerConnection int `json:"max_tunnels_per_connection" toml:"max_tunnels_per_connection"`
}

type QUIC struct {
	MaxDatagramSize                int    `json:"max_datagram_size" toml:"max_datagram_size"`
	InitialMaxStreamsBidi          int    `json:"initial_max_streams_bidi" toml:"initial_max_streams_bidi"`
	CongestionAlgorithm            string `json:"cc_algorithm" toml:"cc_algorithm"`
	InitialCongestionWindowPackets int    `json:"initial_congestion_window_packets" toml:"initial_congestion_window_packets"`
	InitialMaxData                 int    `json:"initial_max_data" toml:"initial_max_data"`
	InitialMaxStreamData           int    `json:"initial_max_stream_data" toml:"initial_max_stream_data"`
	MaxConnectionWindow            int    `json:"max_connection_window" toml:"max_connection_window"`
	MaxStreamWindow                int    `json:"max_stream_window" toml:"max_stream_window"`
	DatagramReceiveQueue           int    `json:"dgram_recv_queue_len" toml:"dgram_recv_queue_len"`
	DatagramSendQueue              int    `json:"dgram_send_queue_len" toml:"dgram_send_queue_len"`
	UDPReceiveBuffer               int    `json:"udp_recv_buffer_size" toml:"udp_recv_buffer_size"`
	UDPSendBuffer                  int    `json:"udp_send_buffer_size" toml:"udp_send_buffer_size"`
	UDPGSO                         bool   `json:"enable_udp_gso" toml:"enable_udp_gso"`
	UDPGRO                         bool   `json:"enable_udp_gro" toml:"enable_udp_gro"`
	DiscoverPMTU                   bool   `json:"discover_pmtu" toml:"discover_pmtu"`
	RetryMode                      string `json:"retry_mode" toml:"retry_mode"`
	RetryConnectionThreshold       int    `json:"retry_connection_threshold" toml:"retry_connection_threshold"`
	RetryTokenTTLSeconds           int    `json:"retry_token_ttl_secs" toml:"retry_token_ttl_secs"`
}

type HTTP2Settings struct {
	InitialStreamWindow     int `json:"initial_stream_window" toml:"initial_stream_window"`
	InitialConnectionWindow int `json:"initial_connection_window" toml:"initial_connection_window"`
	MaxConcurrentStreams    int `json:"max_concurrent_streams" toml:"max_concurrent_streams"`
	MaxHeaderListSize       int `json:"max_header_list_size" toml:"max_header_list_size"`
	MaxSendBufferSize       int `json:"max_send_buffer_size" toml:"max_send_buffer_size"`
	DataFrameBudget         int `json:"data_frame_budget" toml:"data_frame_budget"`
	MaxDatagramSize         int `json:"max_datagram_size" toml:"max_datagram_size"`
}

func Defaults() Config {
	return Config{
		AuthMode: Basic, Listeners: []Listener{{Transport: HTTP3, Port: 443}}, ProtectInternal: true,
		TCP: Proxy{true, 10}, UDP: Proxy{true, 10}, IP: IP{true, "10.89.0.0/16", "fd00:abcd::/64", 1280, true},
		Limits: Limits{60, 10000, 64, 8, 100},
		QUIC: QUIC{MaxDatagramSize: 1350, InitialMaxStreamsBidi: 128, CongestionAlgorithm: "bbr2", InitialCongestionWindowPackets: 32,
			InitialMaxData: 16777216, InitialMaxStreamData: 4194304, MaxConnectionWindow: 25165824, MaxStreamWindow: 16777216,
			DatagramReceiveQueue: 2048, DatagramSendQueue: 2048, UDPReceiveBuffer: 2097152, UDPSendBuffer: 2097152,
			UDPGRO: true, RetryMode: "adaptive", RetryConnectionThreshold: 64, RetryTokenTTLSeconds: 30},
		HTTP2: HTTP2Settings{1048576, 16777216, 128, 8192, 262144, 262144, 65527},
	}
}

func Decode(raw []byte) (Config, error) {
	c := Defaults()
	if !bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) {
		return c, errors.New("expected a MASQUE settings object")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&c); err != nil {
		return c, err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return c, errors.New("expected one MASQUE settings object")
	}
	return c, Validate(c)
}

func ValidateEndpoint(domain string) error {
	if !util.PublicDomain(domain) {
		return errors.New("MASQUE requires a public domain name, not an IP address")
	}
	return nil
}

func Validate(c Config) error {
	if c.AuthMode != Basic && c.AuthMode != ClientCertificate {
		return errors.New("invalid MASQUE authentication mode")
	}
	if len(c.Listeners) == 0 || len(c.Listeners) > 16 {
		return errors.New("MASQUE requires between 1 and 16 listeners")
	}
	seen := map[Listener]bool{}
	for _, l := range c.Listeners {
		if (l.Transport != HTTP3 && l.Transport != HTTP2) || l.Port < 1 || l.Port > 65535 {
			return errors.New("invalid MASQUE listener transport or port")
		}
		if seen[l] {
			return errors.New("duplicate MASQUE listener transport and port")
		}
		seen[l] = true
	}
	if !c.TCP.Enabled && !c.UDP.Enabled && !c.IP.Enabled {
		return errors.New("enable at least one MASQUE proxy")
	}
	for _, p := range []struct {
		name            string
		value, min, max int
	}{
		{"tcp.connect_timeout_secs", c.TCP.ConnectTimeoutSeconds, 1, 300}, {"udp.connect_timeout_secs", c.UDP.ConnectTimeoutSeconds, 1, 300},
		{"ip.mtu", c.IP.MTU, 1280, 65535}, {"limits.idle_timeout_secs", c.Limits.IdleTimeoutSeconds, 1, 86400},
		{"limits.max_connections", c.Limits.MaxConnections, 1, 1000000}, {"limits.max_connections_per_ip", c.Limits.MaxConnectionsPerIP, 1, 1000000},
		{"limits.max_pending_auth_per_ip", c.Limits.MaxPendingAuthPerIP, 1, 1000000}, {"limits.max_tunnels_per_connection", c.Limits.MaxTunnelsPerConnection, 1, 1000000},
		{"quic.max_datagram_size", c.QUIC.MaxDatagramSize, 1200, 65535}, {"quic.initial_max_streams_bidi", c.QUIC.InitialMaxStreamsBidi, 1, 4096},
		{"quic.initial_congestion_window_packets", c.QUIC.InitialCongestionWindowPackets, 1, 1000000},
		{"quic.initial_max_data", c.QUIC.InitialMaxData, 1, 1 << 30}, {"quic.initial_max_stream_data", c.QUIC.InitialMaxStreamData, 1, 256 << 20},
		{"quic.max_connection_window", c.QUIC.MaxConnectionWindow, 1, 1 << 30}, {"quic.max_stream_window", c.QUIC.MaxStreamWindow, 1, 256 << 20},
		{"quic.dgram_recv_queue_len", c.QUIC.DatagramReceiveQueue, 1, 4096}, {"quic.dgram_send_queue_len", c.QUIC.DatagramSendQueue, 1, 4096},
		{"quic.udp_recv_buffer_size", c.QUIC.UDPReceiveBuffer, 0, 16 << 20}, {"quic.udp_send_buffer_size", c.QUIC.UDPSendBuffer, 0, 16 << 20},
		{"quic.retry_connection_threshold", c.QUIC.RetryConnectionThreshold, 1, 1000000}, {"quic.retry_token_ttl_secs", c.QUIC.RetryTokenTTLSeconds, 1, 3600},
		{"http2.initial_stream_window", c.HTTP2.InitialStreamWindow, 1, 16 << 20}, {"http2.initial_connection_window", c.HTTP2.InitialConnectionWindow, 1, 64 << 20},
		{"http2.max_concurrent_streams", c.HTTP2.MaxConcurrentStreams, 1, 4096}, {"http2.max_header_list_size", c.HTTP2.MaxHeaderListSize, 1, 1 << 20},
		{"http2.max_send_buffer_size", c.HTTP2.MaxSendBufferSize, 1, 16 << 20}, {"http2.data_frame_budget", c.HTTP2.DataFrameBudget, 1, 16 << 20},
		{"http2.max_datagram_size", c.HTTP2.MaxDatagramSize, 1280, 65527},
	} {
		if p.value < p.min || p.value > p.max {
			return fmt.Errorf("%s must be between %d and %d", p.name, p.min, p.max)
		}
	}
	if c.QUIC.CongestionAlgorithm != "bbr2" && c.QUIC.CongestionAlgorithm != "cubic" && c.QUIC.CongestionAlgorithm != "reno" {
		return errors.New("invalid QUIC congestion algorithm")
	}
	if c.QUIC.RetryMode != "adaptive" && c.QUIC.RetryMode != "always" && c.QUIC.RetryMode != "off" {
		return errors.New("invalid QUIC retry mode")
	}
	if c.QUIC.InitialMaxData > c.QUIC.MaxConnectionWindow || c.QUIC.InitialMaxStreamData > c.QUIC.MaxStreamWindow {
		return errors.New("initial QUIC windows must not exceed maximum windows")
	}
	for _, p := range []struct {
		raw string
		v4  bool
	}{{c.IP.IPv4Pool, true}, {c.IP.IPv6Pool, false}} {
		prefix, err := netip.ParsePrefix(p.raw)
		if err != nil || prefix.Addr().Is4() != p.v4 || prefix != prefix.Masked() || !privatePool(prefix) || (p.v4 && prefix.Bits() > 30) || (!p.v4 && prefix.Bits() > 120) {
			return errors.New("MASQUE pools must be canonical private subnets with space for client addresses")
		}
	}
	if c.IP.Enabled {
		for _, l := range c.Listeners {
			if l.Transport == HTTP3 && c.QUIC.MaxDatagramSize < c.IP.MTU+48 {
				return errors.New("QUIC datagram size must accommodate the tunnel MTU and protocol overhead")
			}
			if l.Transport == HTTP2 && c.HTTP2.MaxDatagramSize < c.IP.MTU {
				return errors.New("HTTP/2 datagram size must accommodate the tunnel MTU")
			}
		}
	}
	return nil
}

func privatePool(prefix netip.Prefix) bool {
	for _, raw := range []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "fc00::/7"} {
		block := netip.MustParsePrefix(raw)
		if block.Contains(prefix.Addr()) && prefix.Bits() >= block.Bits() {
			return true
		}
	}
	return false
}
