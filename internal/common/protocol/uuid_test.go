package protocol_test

import (
	"bytes"
	digest "laz/internal/common/digest"
	"testing"

	"google.golang.org/protobuf/proto"

	commonproto "laz/generated/nodeproto/agentcommon"
	hysteriaproto "laz/generated/nodeproto/hysteria"
	"laz/internal/common/protocol"

	"laz/internal/common/util"
)

func TestUUIDCodecStrictAndOptional(t *testing.T) {
	id := util.New()
	wire := protocol.ToProtoUUID(id)
	decoded, err := protocol.FromProtoUUID(wire)
	if err != nil || decoded != id || len(wire.Value) != 16 {
		t.Fatalf("roundtrip: %v %v", decoded, err)
	}
	wire.Value[0] ^= 0xff
	if bytes.Equal(wire.Value, id.Bytes()) {
		t.Fatal("wire bytes alias internal identity")
	}
	for _, n := range []int{0, 1, 15, 17, 36} {
		if _, err := protocol.FromProtoUUID(&commonproto.UUID{Value: bytes.Repeat([]byte{1}, n)}); err == nil {
			t.Fatalf("accepted %d bytes", n)
		}
	}
	if _, err := protocol.FromProtoUUID(nil); err == nil {
		t.Fatal("required UUID accepted absence")
	}
	if _, err := protocol.FromProtoUUID(&commonproto.UUID{Value: make([]byte, 16)}); err == nil {
		t.Fatal("accepted zero UUID")
	}
	if id, err := protocol.OptionalFromProtoUUID(nil); err != nil || !id.IsZero() || protocol.ToProtoUUID(id) != nil {
		t.Fatal("optional UUID did not preserve absence")
	}
}

func TestHashCodecAndEnvelopeValidation(t *testing.T) {
	hash := digest.Sum256([]byte("archive content"))
	wire := protocol.ToProtoHash(hash)
	if got, err := protocol.FromProtoHash(wire); err != nil || got != hash {
		t.Fatalf("hash roundtrip: %v %v", got, err)
	}
	for _, n := range []int{0, 16, 31, 33, 64} {
		bad := &commonproto.SHA256Hash{Value: bytes.Repeat([]byte{1}, n)}
		if _, err := protocol.FromProtoHash(bad); err == nil {
			t.Fatalf("accepted %d-byte hash", n)
		}
		message := &hysteriaproto.ServerMessage{EditServerConfig: &hysteriaproto.EditServerConfig{NodeId: protocol.ToProtoUUID(util.New()), ServerConfig: &hysteriaproto.ServerConfig{MasqueradeFilesetId: bad}}}
		if err := protocol.ValidateUUIDs(message); err == nil {
			t.Fatalf("envelope accepted %d-byte hash", n)
		}
	}
	if _, err := protocol.FromProtoHash(&commonproto.SHA256Hash{Value: make([]byte, 32)}); err == nil {
		t.Fatal("accepted absent hash encoded as zero bytes")
	}
	if _, err := protocol.FromProtoHash(nil); err == nil {
		t.Fatal("required hash accepted absence")
	}
	if got, err := protocol.OptionalFromProtoHash(nil); err != nil || !got.IsZero() || protocol.ToProtoHash(got) != nil {
		t.Fatal("optional hash did not preserve absence")
	}
}

func TestEnvelopeValidationChecksNestedAndRepeatedUUIDs(t *testing.T) {
	for _, n := range []int{0, 15, 17, 36} {
		bad := &commonproto.UUID{Value: bytes.Repeat([]byte{1}, n)}
		message := &commonproto.AgentMessage{UsageBatch: &commonproto.UsageBatch{NodeId: protocol.ToProtoUUID(util.New()), Records: []*commonproto.UsageRecord{{ConnectionId: protocol.ToProtoUUID(util.New())}, {ConnectionId: bad}}}}
		if err := protocol.ValidateUUIDs(message); err == nil {
			t.Fatalf("accepted nested %d-byte UUID", n)
		}
	}
	valid := &commonproto.AgentMessage{RequestId: protocol.ToProtoUUID(util.New()), OnlineReport: &commonproto.OnlineReport{NodeId: protocol.ToProtoUUID(util.New()), Connections: []*commonproto.OnlineConnection{{NativeAuthId: "external-not-a-uuid"}}}}
	if err := protocol.ValidateUUIDs(valid); err != nil {
		t.Fatalf("native auth ID treated as internal UUID: %v", err)
	}
}

func TestRequiredUUIDsAndOptionalCursor(t *testing.T) {
	id := protocol.ToProtoUUID(util.New())
	for _, message := range []proto.Message{
		&commonproto.AgentHello{NodeId: id},
		&commonproto.AgentHello{InstallationId: id},
		&commonproto.Heartbeat{},
		&commonproto.AuthRefresh{NodeId: id},
		&commonproto.AuthRefresh{UserId: id},
		&commonproto.UsageRecord{},
		&commonproto.AcknowledgedUsage{},
		&commonproto.RuntimeCommand{},
		&commonproto.RuntimeCommandResult{},
		&commonproto.ServerConfigApplyResult{NodeId: id},
		&hysteriaproto.CredentialChange{},
		&hysteriaproto.EditServerConfig{},
		&commonproto.AgentMessage{Type: "hello"},
		&commonproto.AgentMessage{Type: "usage_batch", UsageBatch: &commonproto.UsageBatch{NodeId: id}},
		&hysteriaproto.ServerMessage{Type: "runtime_command", RuntimeCommand: &commonproto.RuntimeCommand{Id: id}},
	} {
		if err := protocol.ValidateUUIDs(message); err == nil {
			t.Errorf("accepted missing required identity: %T", message)
		}
	}
	request := &commonproto.AgentMessage{Type: "auth_manifest_request", RequestId: id, AuthManifestRequest: &commonproto.AuthManifestRequest{NodeId: id}}
	if err := protocol.ValidateUUIDs(request); err != nil {
		t.Fatalf("optional cursor is required: %v", err)
	}
}
