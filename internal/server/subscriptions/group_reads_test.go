package subscriptions

import (
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	storage "laz/internal/server/storage"
	"testing"
)

type countedGroupStore struct {
	*storage.SecureStore
	users, connections, nodes, profiles, configs, materials int
}

func (s *countedGroupStore) GetUser(id util.UUID) (model.User, error) {
	s.users++
	return s.SecureStore.GetUser(id)
}
func (s *countedGroupStore) GetConnection(id util.UUID) (model.Connection, error) {
	s.connections++
	return s.SecureStore.GetConnection(id)
}
func (s *countedGroupStore) GetNode(id util.UUID) (model.Node, error) {
	s.nodes++
	return s.SecureStore.GetNode(id)
}
func (s *countedGroupStore) GetClientProfile(client, slug string) (model.ClientProfile, error) {
	s.profiles++
	return s.SecureStore.GetClientProfile(client, slug)
}
func (s *countedGroupStore) GetHysteria2NodeConfig(id util.UUID) (model.Hysteria2NodeConfig, error) {
	s.configs++
	return s.SecureStore.GetHysteria2NodeConfig(id)
}
func (s *countedGroupStore) GetHysteria2ConnectionMaterial(id util.UUID) (model.Hysteria2ConnectionMaterial, error) {
	s.materials++
	return s.SecureStore.GetHysteria2ConnectionMaterial(id)
}

func TestGroupExportReadsEachMemberOnce(t *testing.T) {
	st, first := exportFixture(t, model.ProtocolHysteria2, false)
	_, err := st.CreateConnectionBundle(model.ConnectionBundle{GroupID: first.ID, Connection: model.Connection{UserID: first.UserID, NodeID: first.NodeID, Name: "Tablet", Protocol: model.ProtocolHysteria2}, Hysteria2Material: &model.Hysteria2ConnectionMaterial{Password: "secret", PasswordHash: "hash"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"happ-subscription", "hiddify-subscription", "clash-mi-config", "karing-config", "sing-box-config"} {
		t.Run(id, func(t *testing.T) {
			counted := &countedGroupStore{SecureStore: st}
			out, err := NewExporter(counted).BuildGroup(first.UserID, first.ID, "hysteria2", id, "")
			if err != nil {
				t.Fatal(err)
			}
			if out.Body == "" {
				t.Fatal("empty subscription")
			}
			profiles := 1
			if id == "hiddify-subscription" {
				profiles = 0
			}
			if counted.users != 1 || counted.connections != 2 || counted.nodes != 1 || counted.profiles != profiles || counted.configs != 2 || counted.materials != 2 {
				t.Fatalf("redundant reads: users=%d connections=%d nodes=%d profiles=%d configs=%d materials=%d", counted.users, counted.connections, counted.nodes, counted.profiles, counted.configs, counted.materials)
			}
		})
	}
}

func TestCatalogCarriesGroupCapabilities(t *testing.T) {
	for _, protocol := range []model.Protocol{model.ProtocolHysteria2, model.ProtocolAmneziaWG} {
		st, c := exportFixture(t, protocol, false)
		catalog, err := NewExporter(st).Catalog(c.NodeID)
		if err != nil {
			t.Fatal(err)
		}
		for _, choice := range catalog {
			if (choice.Group != nil) != SupportsGroup(GroupRepresentationID(choice.ID)) {
				t.Fatalf("inconsistent capabilities: %+v", choice)
			}
			if choice.Group != nil && choice.Group.ID != GroupRepresentationID(choice.ID) {
				t.Fatalf("wrong group id: %+v", choice)
			}
			if choice.Client == "hiddify" && (choice.Group.Kind != model.ConfigSingBoxJSON || choice.Group.Download) {
				t.Fatal("missing Hiddify group delivery metadata")
			}
		}
	}
}

func TestGroupPreparationDoesNotSerialize(t *testing.T) {
	st, c := exportFixture(t, model.ProtocolHysteria2, false)
	node, err := st.GetNode(c.NodeID)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"clash-mi-config", "karing-config", "sing-box-config", "hiddify-subscription"} {
		out, err := NewExporter(st).build(c, node, id, "", nil, true)
		if err != nil {
			t.Fatal(err)
		}
		if out.Body != "" || out.document == nil {
			t.Fatalf("%s serialized before combining", id)
		}
	}
}
