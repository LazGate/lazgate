package subscriptions

import (
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"strings"
)

type GroupStore interface {
	GetConnectionGroup(util.UUID) (model.ConnectionGroup, error)
	GroupConnectionIDs(util.UUID, util.UUID) ([]util.UUID, error)
}

type groupMember struct {
	connection model.Connection
	node       model.Node
}

func (s *Exporter) groupMembers(userID, groupID util.UUID, protocol string) (model.ConnectionGroup, []groupMember, error) {
	g, err := s.store.GetConnectionGroup(groupID)
	if err != nil {
		return g, nil, err
	}
	if g.UserID != userID {
		return g, nil, CompatibilityError("connection group is unavailable")
	}
	if protocol != "hysteria2" && protocol != "amneziawg" && protocol != "hysteria2+amneziawg" {
		return g, nil, CompatibilityError("unsupported protocol combination")
	}
	user, err := s.store.GetUser(userID)
	if err != nil {
		return g, nil, err
	}
	if user.Status != model.UserStatusActive {
		return g, nil, CompatibilityError("user is not active")
	}
	ids, err := s.store.GroupConnectionIDs(userID, groupID)
	if err != nil {
		return g, nil, err
	}
	members := []groupMember{}
	nodes := map[util.UUID]model.Node{}
	for _, id := range ids {
		c, err := s.store.GetConnection(id)
		if err != nil {
			return g, nil, err
		}
		if c.UserID != userID || c.DesiredStatus != model.ConnectionStatusActive {
			return g, nil, CompatibilityError("connection is unavailable")
		}
		if string(c.Protocol) != protocol && !(protocol == "hysteria2+amneziawg" && (c.Protocol == model.ProtocolHysteria2 || c.Protocol == model.ProtocolAmneziaWG)) {
			continue
		}
		node, loaded := nodes[c.NodeID]
		if !loaded {
			node, err = s.store.GetNode(c.NodeID)
			if err != nil {
				return g, nil, err
			}
			nodes[c.NodeID] = node
		}
		if node.Status == model.StatusDeleted {
			return g, nil, CompatibilityError("server is unavailable")
		}
		members = append(members, groupMember{c, node})
	}
	if len(members) == 0 {
		return g, nil, CompatibilityError("connection group has no active connections")
	}
	return g, members, nil
}

func GroupRepresentationID(id string) string {
	if id == "hiddify-awg" {
		return "hiddify-subscription"
	}
	return id
}
func SupportsGroup(id string) bool {
	switch GroupRepresentationID(id) {
	case "happ-subscription", "hiddify-subscription", "v2box-subscription", "clash-mi-config", "karing-config", "sing-box-config":
		return true
	}
	return false
}

func (s *Exporter) BuildGroup(userID, groupID util.UUID, protocol, id, profile string) (Export, error) {
	if !SupportsGroup(id) {
		return Export{}, CompatibilityError("this application does not support combined subscriptions")
	}
	g, members, err := s.groupMembers(userID, groupID, protocol)
	if err != nil {
		return Export{}, err
	}
	parts := make([]Export, 0, len(members))
	profiles := map[string]model.ClientProfile{}
	for _, member := range members {
		representation := GroupRepresentationID(id)
		if representation == "hiddify-subscription" && member.connection.Protocol == model.ProtocolAmneziaWG {
			representation = "hiddify-awg"
		}
		part, err := s.build(member.connection, member.node, representation, profile, profiles, true)
		if err != nil {
			return Export{}, err
		}
		parts = append(parts, part)
	}
	out := parts[0]
	out.ID = GroupRepresentationID(id)
	out.Name = g.Name
	if out.ProfileMeta.Title != "" {
		out.Name += " · " + out.ProfileMeta.Title
		out.ProfileMeta.Title = out.Name
	}
	out.ConnectionID = util.UUID{}
	out.deferSerialization = false
	names := make([]string, len(parts))
	for i, part := range parts {
		names[i] = part.Name + " · " + members[i].connection.ID.String()[:8]
	}
	switch out.ID {
	case "happ-subscription", "v2box-subscription":
		bodies := make([]string, len(parts))
		for i, part := range parts {
			bodies[i] = part.Body
		}
		out.Body = strings.Join(bodies, "\n") + "\n"
	case "hiddify-subscription":
		outbounds, endpoints := []any{}, []any{}
		for i, part := range parts {
			if members[i].connection.Protocol == model.ProtocolHysteria2 {
				vpn := part.document.(singBoxOutbound)
				vpn.Tag = names[i]
				outbounds = append(outbounds, vpn)
			} else {
				doc := part.document.(map[string]any)
				for _, item := range doc["endpoints"].([]any) {
					item.(map[string]any)["tag"] = names[i]
					endpoints = append(endpoints, item)
				}
			}
		}
		out.Kind, out.Download = model.ConfigSingBoxJSON, true
		out.Notice = hiddifyAWGRepresentation().Notice
		err = out.setDocument(map[string]any{"outbounds": outbounds, "endpoints": endpoints}, "application/json")
	case "clash-mi-config":
		doc := parts[0].document.(map[string]any)
		proxies := []any{}
		ipv6 := true
		for i, part := range parts {
			item := part.document.(map[string]any)
			proxy := item["proxies"].([]any)[0].(map[string]any)
			proxy["name"] = names[i]
			proxies = append(proxies, proxy)
			ipv6 = ipv6 && item["ipv6"] == true
		}
		doc["proxies"] = proxies
		doc["proxy-groups"] = []any{map[string]any{"name": "vpn", "type": "select", "proxies": names}}
		doc["profile"] = map[string]any{"store-selected": true}
		doc["ipv6"] = ipv6
		dns := doc["dns"].(map[string]any)
		dns["ipv6"], dns["nameserver"] = ipv6, []string{"https://1.1.1.1/dns-query#vpn"}
		out.Notice = "Combined subscriptions use DNS 1.1.1.1 through the selected server. IPv6 DNS answers are enabled only when every server supports IPv6."
		err = out.setDocument(doc, "application/yaml")
	case "karing-config":
		doc := parts[0].document.(karingConfig)
		outbounds := []any{}
		for i, part := range parts {
			item := part.document.(karingConfig)
			switch vpn := item.Outbounds[0].(type) {
			case singBoxOutbound:
				vpn.Tag = names[i]
				outbounds = append(outbounds, vpn)
			case map[string]any:
				vpn["tag"] = names[i]
				outbounds = append(outbounds, vpn)
			}
		}
		outbounds = append(outbounds, map[string]any{"type": "selector", "tag": "vpn", "outbounds": names, "default": names[0]})
		doc.Outbounds = append(outbounds, doc.Outbounds[1:]...)
		err = out.setDocument(doc, "application/json")
	case "sing-box-config":
		doc := parts[0].document.(singBoxConfig)
		outbounds := make([]singBoxOutbound, 0, len(parts)+2)
		for i, part := range parts {
			vpn := part.document.(singBoxConfig).Outbounds[0]
			vpn.Tag = names[i]
			outbounds = append(outbounds, vpn)
		}
		outbounds = append(outbounds, singBoxOutbound{Type: "selector", Tag: "vpn", Outbounds: names, Default: names[0]})
		doc.Outbounds = append(outbounds, doc.Outbounds[1:]...)
		err = out.setDocument(doc, "application/json")
	}
	return out, err
}

func (s *Exporter) GroupKaringRuleSet(userID, groupID util.UUID, protocol, slug, revision string, index int) ([]byte, error) {
	_, members, err := s.groupMembers(userID, groupID, protocol)
	if err != nil {
		return nil, err
	}
	return s.KaringRuleSet(userID, members[0].connection.ID, slug, revision, index)
}
