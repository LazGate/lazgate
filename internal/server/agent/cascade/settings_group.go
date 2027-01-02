package cascade

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/provisioning/uninstall"
	"laz/internal/server/common/model"
)

func (s *Service) settingsGroupCommand(ctx context.Context, node, group util.UUID, action string, prepare bool, args ...string) (string, error) {
	record, err := s.Store.GetNode(node)
	if err != nil {
		return "", err
	}
	var component uninstall.Component
	switch record.Type {
	case model.NodeTypeNativeShoes:
		component = uninstall.Shoes
	case model.NodeTypeNativeHy2:
		component = uninstall.Hysteria
	case model.NodeTypeNativeAmneziaWG:
		component = uninstall.Amnezia
	case model.NodeTypeNativeMasque:
		component = uninstall.Masque
	default:
		return "", fmt.Errorf("unsupported settings group host %s", node)
	}
	path, err := uninstall.ProcedureVersion.Path(component)
	if err != nil {
		return "", err
	}
	script := "set -eu\n"
	if prepare {
		script += uninstall.PrepareScript(component)
	}
	script += "/bin/sh " + util.ShellQuote(path) + " settings-group-" + action + " " + group.String()
	for _, arg := range args {
		script += " " + util.ShellQuote(arg)
	}
	raw, err := s.run(ctx, node, script+"\n")
	if err != nil {
		return "", err
	}
	lines := strings.Split(strings.TrimSpace(raw), "\n")
	return lines[len(lines)-1], nil
}

func (s *Service) settingsGroupMembers(p operations.SettingsUpdate) ([]util.UUID, error) {
	var members []util.UUID
	seen := map[util.UUID]bool{p.NodeID: true}
	add := func(id util.UUID) {
		if !id.IsZero() && !seen[id] {
			seen[id] = true
			members = append(members, id)
		}
	}
	for _, job := range p.Related {
		add(job.NodeID)
		add(job.ExecutionNodeID)
		v, err := decode(job)
		if err != nil {
			return nil, err
		}
		if v.Hysteria || !job.UpdateRouting {
			continue
		}
		for _, id := range v.Sources {
			node, err := s.Store.GetNode(id)
			if err != nil {
				return nil, err
			}
			if _, enrolled := settingsRoutingComponent(job, node.Type); enrolled {
				add(id)
			}
		}
	}
	return members, nil
}

func settingsRoutingComponent(job operations.CascadeUpdate, kind model.NodeType) (uninstall.Component, bool) {
	switch kind {
	case model.NodeTypeNativeAmneziaWG:
		return uninstall.Amnezia, slices.Contains(job.ActiveServices, "awg-quick@awg0")
	case model.NodeTypeNativeMasque:
		return uninstall.Masque, slices.Contains(job.ActiveServices, "laz-masque")
	}
	return "", false
}

// SettingsGroup decides on the primary VPN host. Every other participant
// reads that durable decision through a pinned, operation-scoped SSH key.
func (s *Service) SettingsGroup(ctx context.Context, p operations.SettingsUpdate, action string) (string, error) {
	group := p.RecoveryID()
	if action != "init" && action != "close" {
		raw, err := s.settingsGroupCommand(ctx, p.NodeID, group, action, false)
		return parseGroupDecision(raw, err)
	}
	members, err := s.settingsGroupMembers(p)
	if err != nil {
		return "", err
	}
	authority, err := s.Store.GetActiveNodeInstance(p.NodeID)
	if err != nil {
		return "", err
	}
	if action == "close" {
		for _, member := range members {
			if _, err := s.settingsGroupCommand(ctx, member, group, "drop-peer", false); err != nil {
				return "", err
			}
		}
		_, err := s.settingsGroupCommand(ctx, p.NodeID, group, "revoke", false, authority.SSHUser)
		return "", err
	}
	raw, err := s.settingsGroupCommand(ctx, p.NodeID, group, "init", true)
	decision, err := parseGroupDecision(raw, err)
	if err != nil || decision != "pending" {
		return decision, err
	}
	host, port, err := provisioning.SSHEndpoint(authority.Host, authority.SSHPort)
	if err != nil {
		return "", err
	}
	hostKey, err := s.Store.GetSSHHostKey(host, port)
	if err != nil {
		return "", err
	}
	for _, member := range members {
		raw, err := s.settingsGroupCommand(ctx, member, group, "key", true)
		if err != nil {
			return "", err
		}
		public, ok := strings.CutPrefix(raw, "LAZGATE_GROUP_KEY ")
		if !ok {
			return "", fmt.Errorf("не удалось получить ключ чтения решения для узла %s", member)
		}
		if _, err := s.settingsGroupCommand(ctx, p.NodeID, group, "authorize", false, authority.SSHUser, public); err != nil {
			return "", err
		}
		raw, err = s.settingsGroupCommand(ctx, member, group, "endpoint", false, host, strconv.Itoa(port), authority.SSHUser, string(hostKey))
		decision, err = parseGroupDecision(raw, err)
		if err != nil {
			return "", fmt.Errorf("узел %s не может прочитать решение по управляющему SSH на VPN %s: %w", member, host, err)
		}
		if decision != "pending" {
			return decision, nil
		}
	}
	return "pending", nil
}

func parseGroupDecision(raw string, err error) (string, error) {
	if err != nil {
		return "", err
	}
	decision, ok := strings.CutPrefix(raw, "LAZGATE_DECISION ")
	if !ok {
		return "", fmt.Errorf("узел не подтвердил решение группы настроек")
	}
	switch decision {
	case "pending", "commit", "abort", "absent":
		return decision, nil
	default:
		return "", fmt.Errorf("неизвестное решение группы настроек: %s", decision)
	}
}
