package cascade

import (
	"reflect"
	"testing"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

func topology() (State, Node, Node, Node) {
	host := util.New()
	a := Node{ID: util.New(), HostID: host, Type: model.NodeTypeNativeAmneziaWG}
	m := Node{ID: util.New(), HostID: host, Type: model.NodeTypeNativeMasque}
	b := Node{ID: util.New(), HostID: util.New(), Type: model.NodeTypeNativeAmneziaWG}
	return State{Nodes: []Node{a, m, b}}, a, m, b
}

func TestSharedLinkRequiresExplicitMembership(t *testing.T) {
	s, a, m, b := topology()
	p, err := s.Attach(a.ID, b.ID, Policy{Default: Tunnel}, nil)
	if err != nil || !p.CreateLink {
		t.Fatal(p, err)
	}
	s.Links = append(s.Links, p.Link)
	s.Memberships = append(s.Memberships, p.Membership)
	if _, _, err := s.Detach(m.ID); err == nil {
		t.Fatal("colocated MASQUE was implicitly enrolled")
	}
	q, err := s.Attach(m.ID, b.ID, Policy{Default: Direct}, nil)
	if err != nil || q.CreateLink || q.Link != p.Link || q.Membership.Policy.Default != Direct {
		t.Fatal("link/credentials were not reused with independent policy", q, err)
	}
	s.Memberships = append(s.Memberships, q.Membership)
	if link, remove, err := s.Detach(a.ID); err != nil || remove || link != p.Link {
		t.Fatal("detaching one member destroys shared tunnel", remove, err)
	}
	s.Memberships = s.Memberships[1:]
	if _, remove, err := s.Detach(m.ID); err != nil || !remove {
		t.Fatal("last member must release the tunnel", remove, err)
	}
	if len(q.LockNodeIDs) != 3 {
		t.Fatal("operation must lock both host VPNs and the exit")
	}
}

func TestSharedHostCannotChooseAnotherAmneziaExit(t *testing.T) {
	s, a, m, b := topology()
	p, _ := s.Attach(a.ID, b.ID, Policy{Default: Tunnel}, nil)
	s.Links = []Link{p.Link}
	s.Memberships = []Membership{p.Membership}
	c := Node{ID: util.New(), HostID: util.New(), Type: model.NodeTypeNativeAmneziaWG}
	s.Nodes = append(s.Nodes, c)
	if _, err := s.Attach(m.ID, c.ID, Policy{Default: Tunnel}, nil); err == nil {
		t.Fatal("second exit accepted")
	}
}

func TestCyclesAndSameHostAreRejected(t *testing.T) {
	s, a, m, b := topology()
	if _, err := s.Attach(m.ID, a.ID, Policy{Default: Tunnel}, nil); err == nil {
		t.Fatal("same host exit accepted")
	}
	p, _ := s.Attach(a.ID, b.ID, Policy{Default: Tunnel}, nil)
	s.Links = []Link{p.Link}
	s.Memberships = []Membership{p.Membership}
	if _, err := s.Attach(b.ID, a.ID, Policy{Default: Tunnel}, nil); err == nil {
		t.Fatal("cycle accepted")
	}
	c := Node{ID: util.New(), HostID: util.New(), Type: model.NodeTypeNativeAmneziaWG}
	s.Nodes = append(s.Nodes, c)
	q, err := s.Attach(b.ID, c.ID, Policy{Default: Tunnel}, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.Links = append(s.Links, q.Link)
	if _, err := s.Attach(c.ID, a.ID, Policy{Default: Tunnel}, nil); err == nil {
		t.Fatal("multi-hop cycle accepted")
	}
}

func TestProtocolPairs(t *testing.T) {
	types := []model.NodeType{model.NodeTypeNativeHy2, model.NodeTypeNativeAmneziaWG, model.NodeTypeNativeMasque}
	for _, source := range types {
		for _, exit := range types {
			want := source == model.NodeTypeNativeHy2 && exit == model.NodeTypeNativeHy2 ||
				source != model.NodeTypeNativeHy2 && exit == model.NodeTypeNativeAmneziaWG
			if Compatible(source, exit) != want {
				t.Fatalf("unexpected compatibility: %s -> %s", source, exit)
			}
		}
	}
}

func TestNormalizeRules(t *testing.T) {
	input := Policy{Default: Tunnel, Rules: []Rule{
		{Kind: Network, Values: []string{"192.0.2.7/24", "192.0.2.0/24", "2001:db8::1"}, Action: Direct},
		{Kind: Country, Values: []string{"ru", "RU"}, Action: Direct},
		{Kind: Domain, Values: []string{"*.RU", "Example.COM."}, Action: Tunnel},
	}}
	want := Policy{Default: Tunnel, Rules: []Rule{
		{Kind: Network, Values: []string{"192.0.2.0/24", "2001:db8::1/128"}, Action: Direct},
		{Kind: Country, Values: []string{"RU"}, Action: Direct},
		{Kind: Domain, Values: []string{"ru", "example.com"}, Action: Tunnel},
	}}
	got, err := Normalize(input, model.NodeTypeNativeHy2, map[string]bool{"RU": true})
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, err)
	}
	if input.Rules[0].Values[0] != "192.0.2.7/24" {
		t.Fatal("normalization modified input")
	}
	for _, kind := range []model.NodeType{model.NodeTypeNativeAmneziaWG, model.NodeTypeNativeMasque} {
		if _, err := Normalize(input, kind, map[string]bool{"RU": true}); err == nil {
			t.Fatal("domain routing accepted for", kind)
		}
	}
}

func TestInvalidRules(t *testing.T) {
	for _, r := range []Rule{
		{Kind: Network, Action: Direct, Values: []string{"1.2.3.999"}},
		{Kind: Network, Action: Direct, Values: []string{"fe80::1%eth0"}},
		{Kind: Country, Action: Direct, Values: []string{"ZZ"}},
		{Kind: Domain, Action: Direct, Values: []string{"*.ru);exec()"}},
		{Kind: Domain, Action: Direct, Values: []string{"192.0.2.1"}},
		{Kind: Domain, Action: Direct, Values: []string{"a..ru"}},
		{Kind: Domain, Action: Direct, Values: nil},
		{Kind: Network, Action: "fallback", Values: []string{"0.0.0.0/0"}},
	} {
		if _, err := Normalize(Policy{Default: Tunnel, Rules: []Rule{r}}, model.NodeTypeNativeHy2, nil); err == nil {
			t.Fatal("invalid rule accepted", r)
		}
	}
}

func TestUnknownHostRejected(t *testing.T) {
	s, a, _, b := topology()
	s.Nodes[0].HostID = util.UUID{}
	if _, err := s.Attach(a.ID, b.ID, Policy{Default: Tunnel}, nil); err == nil {
		t.Fatal("cannot safely share links without host identity")
	}
}

func TestNormalizeIDNDomains(t *testing.T) {
	p := Policy{Default: Direct, Rules: []Rule{{Kind: Domain, Action: Tunnel, Values: []string{"*.РФ.", "xn--p1ai", "пример.рф"}}}}
	got, err := Normalize(p, model.NodeTypeNativeHy2, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Rules[0].Values) != 2 || got.Rules[0].Values[0] != "xn--p1ai" || got.Rules[0].Values[1] != "xn--e1afmkfd.xn--p1ai" {
		t.Fatal(got)
	}
	if p.Rules[0].Values[0] != "*.РФ." {
		t.Fatal("mutated caller")
	}
}
