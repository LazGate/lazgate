package enrollment

import (
	"errors"
	"net"

	"laz/internal/common/util"
	nativeawg "laz/internal/server/agent/amnezia/config"
	"laz/internal/server/common/model"
	"laz/internal/server/subscriptions"
)

type Store interface {
	GetAmneziaWGNodeConfig(util.UUID) (model.AmneziaWGNodeConfig, error)
	ListAmneziaWGAssignedIPv4(util.UUID) ([]string, error)
}

type Adapter struct {
	Store Store
}

func (a Adapter) Prepare(node model.Node, connection model.Connection) (model.ConnectionBundle, error) {
	config, err := a.Store.GetAmneziaWGNodeConfig(connection.NodeID)
	if err != nil {
		return model.ConnectionBundle{}, err
	}
	privateKey, publicKey, err := nativeawg.GenerateKeyPair()
	if err != nil {
		return model.ConnectionBundle{}, err
	}
	psk, err := nativeawg.GeneratePresharedKey()
	if err != nil {
		return model.ConnectionBundle{}, err
	}
	materials, err := a.Store.ListAmneziaWGAssignedIPv4(connection.NodeID)
	if err != nil {
		return model.ConnectionBundle{}, err
	}
	assigned, err := nextAvailableIPv4(config, materials)
	if err != nil {
		return model.ConnectionBundle{}, err
	}
	material := model.AmneziaWGConnectionMaterial{ConnectionID: connection.ID, NodeID: connection.NodeID, ClientPublicKey: publicKey, ClientPrivateKey: privateKey, PresharedKey: psk, AssignedIPv4: assigned}
	conf, err := subscriptions.RenderClientConf(config, material)
	if err != nil {
		return model.ConnectionBundle{}, err
	}
	title := subscriptions.ConfigName(node, connection.Name)
	issued := subscriptions.NewIssuedAmneziaConf(connection.ID, title, conf)
	return model.ConnectionBundle{ExpectedNodeConfigVersionMS: config.ConfigVersionMS, Connection: connection, AmneziaWGMaterial: &material, Configs: []model.IssuedConfig{issued}}, nil
}

func nextAvailableIPv4(config model.AmneziaWGNodeConfig, materials []string) (string, error) {
	first, last := net.ParseIP(config.FirstClientIPv4).To4(), net.ParseIP(config.LastClientIPv4).To4()
	if first == nil || last == nil || compareIP(first, last) > 0 {
		return "", errors.New("invalid amneziawg IPv4 pool")
	}
	used := map[string]bool{}
	used[config.ServerIPv4] = true
	for _, material := range materials {
		used[material] = true
	}
	for current := append(net.IP(nil), first...); compareIP(current, last) <= 0; current = nextIP(current) {
		if !used[current.String()] {
			return current.String(), nil
		}
	}
	return "", errors.New("amneziawg IPv4 pool exhausted")
}

func compareIP(a, b net.IP) int {
	for i := 0; i < net.IPv4len; i++ {
		if a[i] < b[i] {
			return -1
		}
		if a[i] > b[i] {
			return 1
		}
	}
	return 0
}

func nextIP(ip net.IP) net.IP {
	out := append(net.IP(nil), ip...)
	for i := len(out) - 1; i >= 0; i-- {
		out[i]++
		if out[i] != 0 {
			break
		}
	}
	return out
}
