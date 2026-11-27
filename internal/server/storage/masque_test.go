package store

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	agentprotocol "laz/internal/server/agent/common"
	"laz/internal/server/common/model"
	"testing"
)

func TestMasqueManifestProjection(t *testing.T) {
	st := openTargetSQLite(t)
	user := mustCreateUser(t, st, "masque-user")
	node := mustCreateNode(t, st, model.NodeTypeNativeMasque, "masque")
	other := mustCreateNode(t, st, model.NodeTypeNativeMasque, "other")
	bundle, err := st.CreateConnectionBundle(model.ConnectionBundle{
		Connection:     model.Connection{UserID: user.ID, NodeID: node.ID, Name: "Phone", Protocol: model.ProtocolMasque},
		MasqueMaterial: &model.MasqueConnectionMaterial{Password: "secret", PasswordHash: "hash"},
		Configs:        []model.IssuedConfig{{Kind: "masque", Name: "Phone", Config: "test"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, status := range []model.ConnectionStatus{model.ConnectionStatusActive, model.ConnectionStatusHeld, model.ConnectionStatusActive, model.ConnectionStatusDeleted} {
		if _, err := st.UpdateConnectionDesiredStatus(bundle.Connection.ID, status); err != nil {
			t.Fatal(err)
		}
		rows, err := st.ListMasqueSyncConnections(context.Background(), node.ID, agentprotocol.Query{PageSize: 1000})
		if err != nil || len(rows) != 1 || rows[0].ConnectionID != bundle.Connection.ID || rows[0].Material.PasswordHash != "hash" || rows[0].Active != (status == model.ConnectionStatusActive) {
			t.Fatalf("%+v %v", rows, err)
		}
	}
	rows, err := st.ListMasqueSyncConnections(context.Background(), other.ID, agentprotocol.Query{PageSize: 1000})
	if err != nil || len(rows) != 0 {
		t.Fatalf("cross-node credentials: %+v %v", rows, err)
	}
	hyRows, err := st.ListHysteriaSyncConnections(context.Background(), node.ID, agentprotocol.Query{PageSize: 1000})
	if err != nil || len(hyRows) != 0 {
		t.Fatalf("cross-protocol credentials: %+v %v", hyRows, err)
	}
}

func TestMasqueCertificateProjection(t *testing.T) {
	raw := openTargetSQLite(t)
	st, err := WrapSecrets(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	user := mustCreateUser(t, st, "certificate")
	node := mustCreateNode(t, st, model.NodeTypeNativeMasque, "certificate")
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	bundle, err := st.CreateConnectionBundle(model.ConnectionBundle{
		Connection:     model.Connection{UserID: user.ID, NodeID: node.ID, Name: "Certificate", Protocol: model.ProtocolMasque},
		MasqueMaterial: &model.MasqueConnectionMaterial{PublicKeySPKI: der},
		Configs:        []model.IssuedConfig{{Kind: "masque", Name: "Certificate", Config: "test"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := st.ListMasqueSyncConnections(context.Background(), node.ID, agentprotocol.Query{PageSize: 1000})
	if err != nil || len(rows) != 1 || !rows[0].Active || !bytes.Equal(rows[0].Material.PublicKeySPKI, der) || rows[0].Material.PasswordHash != "" {
		t.Fatal(rows, err)
	}
	if _, err = st.UpdateConnectionDesiredStatus(bundle.Connection.ID, model.ConnectionStatusHeld); err != nil {
		t.Fatal(err)
	}
	rows, err = st.ListMasqueSyncConnections(context.Background(), node.ID, agentprotocol.Query{PageSize: 1000})
	if err != nil || len(rows) != 1 || rows[0].Active {
		t.Fatal(rows, err)
	}
}

func TestMasquePasswordEncryptedAtRest(t *testing.T) {
	raw := openTargetSQLite(t)
	st, err := WrapSecrets(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	user := mustCreateUser(t, st, "secure-masque")
	node := mustCreateNode(t, st, model.NodeTypeNativeMasque, "secure-masque")
	bundle, err := st.CreateConnectionBundle(model.ConnectionBundle{
		Connection:     model.Connection{UserID: user.ID, NodeID: node.ID, Name: "Phone", Protocol: model.ProtocolMasque},
		MasqueMaterial: &model.MasqueConnectionMaterial{Password: "secret", PasswordHash: "hash"},
		Configs:        []model.IssuedConfig{{Kind: "masque", Name: "Phone", Config: "secret-config"}},
	})
	if err != nil || bundle.MasqueMaterial.Password != "secret" {
		t.Fatal(bundle, err)
	}
	assertEncryptedColumn(t, raw, `select password_encrypted from masque_connection_materials where connection_id=?`, "secret", bundle.Connection.ID)
	rows, err := st.ListMasqueSyncConnections(context.Background(), node.ID, agentprotocol.Query{PageSize: 1000})
	if err != nil || len(rows) != 1 || rows[0].Material.PasswordHash != "hash" {
		t.Fatal(rows, err)
	}
}
