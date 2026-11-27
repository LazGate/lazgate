package cascade

import (
	"net/netip"
	"sort"
	"strings"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

func managementHost(raw string) string {
	host := strings.Trim(strings.TrimSpace(raw), "[]")
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Unmap().String()
	}
	return strings.ToLower(strings.TrimSuffix(host, "."))
}

func SameManagementHost(a, b Node) bool {
	host := managementHost(a.ManagementHost)
	return host != "" && host == managementHost(b.ManagementHost)
}

// OperationNodes closes over cascade links and colocated installations. Locking
// connected components also prevents concurrent disjoint edits forming a cycle.
// Unrelated components are never reserved. Unknown hosts use the SSH address as
// a conservative hint; preparation repeats this calculation after discovery.
func (s State) OperationNodes(seeds ...util.UUID) []util.UUID {
	nodes := map[util.UUID]Node{}
	edges := map[util.UUID][]util.UUID{}
	connect := func(a, b util.UUID) {
		if !a.IsZero() && !b.IsZero() {
			edges[a] = append(edges[a], b)
			edges[b] = append(edges[b], a)
		}
	}
	hosts := map[util.UUID]util.UUID{}
	addresses := map[string][]util.UUID{}
	unverified := map[string]bool{}
	for _, n := range s.Nodes {
		if n.Status == model.StatusDeleted {
			continue
		}
		nodes[n.ID] = n
		if !n.HostID.IsZero() {
			connect(n.ID, hosts[n.HostID])
			hosts[n.HostID] = n.ID
		}
		if address := managementHost(n.ManagementHost); address != "" {
			addresses[address] = append(addresses[address], n.ID)
			unverified[address] = unverified[address] || n.HostID.IsZero()
		}
	}
	for address, ids := range addresses {
		if unverified[address] {
			for _, id := range ids[1:] {
				connect(ids[0], id)
			}
		}
	}
	exits := map[util.UUID]util.UUID{}
	for _, link := range s.Links {
		exits[link.ID] = link.ExitNodeID
	}
	for _, member := range s.Memberships {
		connect(member.NodeID, exits[member.LinkID])
	}
	seen := map[util.UUID]bool{}
	pending := append([]util.UUID(nil), seeds...)
	for len(pending) > 0 {
		id := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if id.IsZero() || seen[id] {
			continue
		}
		if _, ok := nodes[id]; !ok {
			continue
		}
		seen[id] = true
		pending = append(pending, edges[id]...)
	}
	ids := make([]util.UUID, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
	return ids
}
