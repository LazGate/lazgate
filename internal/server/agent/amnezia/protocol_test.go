package amnezia

import (
	"context"
	"testing"

	commonproto "laz/generated/nodeproto/agentcommon"
	protocol "laz/internal/common/protocol"
	"laz/internal/common/util"
	nativeawg "laz/internal/server/agent/amnezia/config"
	agentprotocol "laz/internal/server/agent/common"
	"laz/internal/server/common/model"
)

func TestBuildAmneziaCredentialChange(t *testing.T) {
	material := model.AmneziaWGSyncMaterial{
		PersistentKeepalive: nativeawg.DefaultPersistentKeepalive,
		ConnectionID:        util.MustParse("636f6e6e-6563-7469-6f6e-2d3100000000"), DesiredStatus: model.ConnectionStatusActive,
		ClientPublicKey: " public-key ", PresharedKey: " preshared-key ", AssignedIPv4: "10.8.1.2",
	}
	upsert, err := buildAmneziaCredentialChange(context.Background(), agentprotocol.StoredConnection[model.AmneziaWGSyncMaterial]{Active: true, Material: material})
	if err != nil {
		t.Fatal(err)
	}
	payload := upsert.GetPayload()
	if protocol.UUIDValue(upsert.GetConnectionId()) != util.MustParse("636f6e6e-6563-7469-6f6e-2d3100000000") || upsert.GetOp() != commonproto.CredentialChangeOp_CREDENTIAL_CHANGE_OP_UPSERT || payload.GetPublicKey() != "public-key" || payload.GetPresharedKey() != "preshared-key" || payload.GetAssignedIpv4() != "10.8.1.2" || payload.GetPersistentKeepalive() != nativeawg.DefaultPersistentKeepalive {
		t.Fatalf("unexpected upsert change: %+v", upsert)
	}

	deleted, err := buildAmneziaCredentialChange(context.Background(), agentprotocol.StoredConnection[model.AmneziaWGSyncMaterial]{Material: material})
	if err != nil {
		t.Fatal(err)
	}
	if protocol.UUIDValue(deleted.GetConnectionId()) != util.MustParse("636f6e6e-6563-7469-6f6e-2d3100000000") || deleted.GetOp() != commonproto.CredentialChangeOp_CREDENTIAL_CHANGE_OP_DELETE || deleted.GetPayload() != nil {
		t.Fatalf("unexpected delete change: %+v", deleted)
	}
}

func TestIPv6CredentialContainsAllocatedAddress(t *testing.T) {
	nodeID := util.New()
	material := model.AmneziaWGSyncMaterial{
		NodeID: nodeID, OutgoingIPv6: true,
		ConnectionID: util.New(), DesiredStatus: model.ConnectionStatusActive,
		AssignedIPv4: "10.8.1.2", ClientPublicKey: "key",
	}
	msg, err := buildAmneziaCredentialChange(context.Background(), agentprotocol.StoredConnection[model.AmneziaWGSyncMaterial]{Active: true, Material: material})
	if err != nil {
		t.Fatal(err)
	}
	if msg.Payload.AssignedIpv6 == "" || msg.Payload.AssignedIpv4 != "10.8.1.2" {
		t.Fatal(msg.Payload)
	}
	material.OutgoingIPv6 = false
	msg, err = buildAmneziaCredentialChange(context.Background(), agentprotocol.StoredConnection[model.AmneziaWGSyncMaterial]{Active: true, Material: material})
	if err != nil || msg.Payload.AssignedIpv6 != "" {
		t.Fatal(msg, err)
	}
}
