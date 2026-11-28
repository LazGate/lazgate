package store

import (
	"encoding/json"
	"strings"
	"testing"

	"laz/internal/server/common/model"
)

func TestAppleRepresentationInsertReturning(t *testing.T) {
	testAppleRepresentationInsertReturning(t, openTargetSQLite(t))
}

func testAppleRepresentationInsertReturning(t *testing.T, raw *SQLStore) {
	t.Helper()
	st, err := WrapSecrets(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	for _, conflict := range []bool{false, true} {
		name := "returning-created"
		if conflict {
			name = "returning-conflict"
		}
		t.Run(name, func(t *testing.T) {
			user := mustCreateUser(t, st, name)
			node := mustCreateNode(t, st, model.NodeTypeNativeMasque, name)
			bundle, err := st.CreateConnectionBundle(model.ConnectionBundle{Connection: model.Connection{UserID: user.ID, NodeID: node.ID, Protocol: model.ProtocolMasque, Name: "Phone"}, MasqueMaterial: &model.MasqueConnectionMaterial{Password: "test", PasswordHash: "test-hash"}})
			if err != nil {
				t.Fatal(err)
			}
			winner := model.AppleRepresentationData{ProfileUUID: bundle.Connection.ID.Derive("winner-profile").String(), RelayUUID: bundle.Connection.ID.Derive("winner-relay").String(), IdentityUUID: bundle.Connection.ID.Derive("winner-identity").String(), Password: "winner-password"}
			payload, err := json.Marshal(winner)
			if err != nil {
				t.Fatal(err)
			}
			encrypted := string(payload)
			if err = st.encrypt(&encrypted); err != nil {
				t.Fatal(err)
			}
			original := raw.rebinder
			defer func() { raw.rebinder = original }()
			reads := 0
			inserted := false
			raw.rebinder = func(query string) string {
				if strings.HasPrefix(query, "select data_encrypted from connection_representation_data") {
					reads++
				}
				if conflict && strings.HasPrefix(query, "insert into connection_representation_data") {
					// Deterministically reproduce another creator committing between our
					// initial SELECT and INSERT. This write bypasses the instrumentation.
					_, e := raw.db.Exec(original(`insert into connection_representation_data(connection_id,representation,data_encrypted) values(?,?,?)`), raw.sqlArgs(bundle.Connection.ID, "apple-relay", encrypted)...)
					if e != nil {
						t.Fatal(e)
					}
					inserted = true
				}
				return original(query)
			}
			got, err := st.AppleRepresentationData(bundle.Connection.ID)
			if err != nil {
				t.Fatal(err)
			}
			expectedReads := 1
			if conflict {
				expectedReads = 2
				if !inserted || got != winner {
					t.Fatal("did not return the concurrent winner")
				}
			} else if got.Password == "" || got.ProfileUUID != bundle.Connection.ID.Derive("apple-profile").String() {
				t.Fatal("invalid inserted metadata")
			}
			if reads != expectedReads {
				t.Fatalf("SELECT count=%d, want %d", reads, expectedReads)
			}
			raw.rebinder = original
			saved, err := st.AppleRepresentationData(bundle.Connection.ID)
			if err != nil || saved != got {
				t.Fatal("returned data differs from stored data", err)
			}
		})
	}
}
