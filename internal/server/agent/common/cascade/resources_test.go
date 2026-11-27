package cascade

import (
	"slices"
	"testing"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

func TestOperationNodesOnlyConnectedHosts(t *testing.T) {
	state, a, m, b := topology()
	c := Node{ID: util.New(), HostID: util.New()}
	unrelated := Node{ID: util.New(), HostID: util.New()}
	deleted := Node{ID: util.New(), HostID: a.HostID, Status: model.StatusDeleted}
	state.Nodes = append(state.Nodes, c, unrelated, deleted)
	link := Link{ID: util.New(), HostID: b.HostID, ExitNodeID: c.ID}
	state.Links = append(state.Links, link)
	state.Memberships = append(state.Memberships, Membership{NodeID: b.ID, LinkID: link.ID})
	got := state.OperationNodes(a.ID, b.ID)
	for _, id := range []util.UUID{a.ID, m.ID, b.ID, c.ID} {
		if !slices.Contains(got, id) {
			t.Fatal("missing participant", id, got)
		}
	}
	if len(got) != 4 {
		t.Fatal("unrelated or deleted node locked", got)
	}
	// Changing an exit keeps the old exit and all members of the shared link.
	state.Links = append(state.Links, Link{ID: util.New(), HostID: a.HostID, ExitNodeID: b.ID})
	state.Memberships = append(state.Memberships, Membership{NodeID: a.ID, LinkID: state.Links[1].ID})
	got = state.OperationNodes(m.ID, c.ID)
	if len(got) != 4 {
		t.Fatal(got)
	}
}

func TestOperationNodesUnknownAliases(t *testing.T) {
	host := util.New()
	a := Node{ID: util.New(), HostID: host, ManagementHost: "[2001:db8::1]"}
	b := Node{ID: util.New(), ManagementHost: "2001:0db8::1"}
	c := Node{ID: util.New(), HostID: util.New(), ManagementHost: "2001:db8::1"}
	state := State{Nodes: []Node{a, b, c}}
	if got := state.OperationNodes(a.ID); len(got) != 3 {
		t.Fatal("unverified address aliases must be protected", got)
	}
	state.Nodes[1].HostID = host
	got := state.OperationNodes(a.ID)
	if len(got) != 2 || slices.Contains(got, c.ID) {
		t.Fatal("verified different host was locked", got)
	}
	state.Nodes[1].ManagementHost = "other-address.example"
	if got := state.OperationNodes(a.ID); len(got) != 2 {
		t.Fatal("verified aliases not locked", got)
	}
}

func TestOperationNodesProtectCycleValidation(t *testing.T) {
	state := State{}
	for range 4 {
		state.Nodes = append(state.Nodes, Node{ID: util.New(), HostID: util.New()})
	}
	// Existing B -> C and D -> A. Concurrent A -> B and C -> D would form a cycle.
	for _, pair := range [][2]int{{1, 2}, {3, 0}} {
		link := Link{ID: util.New(), HostID: state.Nodes[pair[0]].HostID, ExitNodeID: state.Nodes[pair[1]].ID}
		state.Links = append(state.Links, link)
		state.Memberships = append(state.Memberships, Membership{NodeID: state.Nodes[pair[0]].ID, LinkID: link.ID})
	}
	one := state.OperationNodes(state.Nodes[0].ID, state.Nodes[1].ID)
	two := state.OperationNodes(state.Nodes[2].ID, state.Nodes[3].ID)
	if len(one) != 4 || !slices.Equal(one, two) {
		t.Fatal("cycle-producing operations could run independently", one, two)
	}
}
