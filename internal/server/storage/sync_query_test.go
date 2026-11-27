package store

import (
	"context"
	"fmt"
	"testing"

	"laz/internal/common/util"
	agentprotocol "laz/internal/server/agent/common"
	"laz/internal/server/common/model"
)

func TestSyncSQLFiltersBeforePagination(t *testing.T) {
	for _, kind := range []model.Protocol{model.ProtocolHysteria2, model.ProtocolAmneziaWG, model.ProtocolMasque} {
		t.Run(string(kind), func(t *testing.T) {
			st := openTargetSQLite(t)
			u := mustCreateUser(t, st, "sync")
			nodeType := model.NodeTypeNativeHy2
			if kind == model.ProtocolAmneziaWG {
				nodeType = model.NodeTypeNativeAmneziaWG
			}
			if kind == model.ProtocolMasque {
				nodeType = model.NodeTypeNativeMasque
			}
			n := mustCreateNode(t, st, nodeType, "sync")
			if kind == model.ProtocolAmneziaWG {
				if _, err := st.CreateAmneziaWGNodeConfig(testAmneziaWGNodeConfig(n.ID)); err != nil {
					t.Fatal(err)
				}
			}
			ids := make([]util.UUID, 5)
			for i := range ids {
				ids[i] = util.MustParse(fmt.Sprintf("00000000-0000-4000-8000-%012d", i+1))
				b := model.ConnectionBundle{Connection: model.Connection{ID: ids[i], NodeID: n.ID, UserID: u.ID, Protocol: kind, Name: fmt.Sprint(i)}}
				b.Configs = []model.IssuedConfig{{Kind: "test", Name: "sync", Config: "test"}}
				switch kind {
				case model.ProtocolHysteria2:
					b.Hysteria2Material = &model.Hysteria2ConnectionMaterial{PasswordHash: "hash", Password: "secret"}
				case model.ProtocolMasque:
					b.MasqueMaterial = &model.MasqueConnectionMaterial{PasswordHash: "hash", Password: "secret"}
				case model.ProtocolAmneziaWG:
					b.AmneziaWGMaterial = &model.AmneziaWGConnectionMaterial{ClientPublicKey: fmt.Sprint("key", i), ClientPrivateKey: "private", PresharedKey: "psk", AssignedIPv4: fmt.Sprintf("10.8.1.%d", i+2)}
				}
				if _, err := st.CreateConnectionBundle(b); err != nil {
					t.Fatal(err)
				}
				version := []int64{9, 0, 10, 11, 12}[i]
				status := model.ConnectionStatusActive
				if i == 2 {
					status = model.ConnectionStatusDeleted
				}
				if _, err := st.exec(`update connections set desired_version_ms=?, desired_status=? where id=?`, version, status, ids[i]); err != nil {
					t.Fatal(err)
				}
			}
			read := func(q agentprotocol.Query) ([]util.UUID, []bool, error) {
				var result []util.UUID
				var active []bool
				switch kind {
				case model.ProtocolHysteria2:
					rows, err := st.ListHysteriaSyncConnections(context.Background(), n.ID, q)
					for _, r := range rows {
						result = append(result, r.ConnectionID)
						active = append(active, r.Active)
					}
					return result, active, err
				case model.ProtocolMasque:
					rows, err := st.ListMasqueSyncConnections(context.Background(), n.ID, q)
					for _, r := range rows {
						result = append(result, r.ConnectionID)
						active = append(active, r.Active)
					}
					return result, active, err
				default:
					rows, err := st.ListAmneziaWGSyncConnections(context.Background(), n.ID, q)
					for _, r := range rows {
						result = append(result, r.ConnectionID)
						active = append(active, r.Active)
					}
					return result, active, err
				}
			}
			q := agentprotocol.Query{SinceManifestStartedAtMS: 10, PageSize: 1}
			for i := 2; i < len(ids); i++ {
				got, active, err := read(q)
				if err != nil || len(got) != 1 || got[0] != ids[i] || active[0] != (i != 2) {
					t.Fatalf("page %d: %v %v %v", i, got, active, err)
				}
				q.FromConnectionID = got[0]
			}
			if got, _, err := read(q); err != nil || len(got) != 0 {
				t.Fatal(got, err)
			}
			q = agentprotocol.Query{Full: true, FromConnectionID: ids[1], PageSize: 1}
			if got, _, err := read(q); err != nil || len(got) != 1 || got[0] != ids[3] {
				t.Fatal(got, err)
			}
			q = agentprotocol.Query{SinceManifestStartedAtMS: 13, PageSize: 1}
			if got, _, err := read(q); err != nil || len(got) != 0 {
				t.Fatal(got, err)
			}
			if _, _, err := read(agentprotocol.Query{}); err == nil {
				t.Fatal("invalid page size accepted")
			}
		})
	}
}
