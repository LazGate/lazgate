package common

import (
	"testing"

	commonproto "laz/generated/nodeproto/agentcommon"
	"laz/internal/common/protocol"
	"laz/internal/common/queue"
	"laz/internal/common/util"

	"google.golang.org/protobuf/proto"
)

func TestBinaryTrafficPayloadValidation(t *testing.T) {
	id := util.New()
	valid := func() *commonproto.UsageBatch {
		return &commonproto.UsageBatch{FromMs: 1, ToMs: 2, Records: []*commonproto.UsageRecord{{ConnectionId: protocol.ToProtoUUID(id), RxBytes: 1}}}
	}
	for _, tc := range []struct {
		name   string
		change func(*commonproto.UsageBatch)
	}{
		{"node_in_payload", func(b *commonproto.UsageBatch) { b.NodeId = protocol.ToProtoUUID(util.New()) }},
		{"bad_uuid", func(b *commonproto.UsageBatch) { b.Records[0].ConnectionId.Value = []byte{1} }},
		{"missing_uuid", func(b *commonproto.UsageBatch) { b.Records[0].ConnectionId = nil }},
		{"negative", func(b *commonproto.UsageBatch) { b.Records[0].RxBytes = -1 }},
		{"duplicate", func(b *commonproto.UsageBatch) { b.Records = append(b.Records, b.Records[0]) }},
		{"empty", func(b *commonproto.UsageBatch) { b.Records = nil }},
		{"backward", func(b *commonproto.UsageBatch) { b.ToMs = 0 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := valid()
			tc.change(b)
			raw, err := proto.Marshal(b)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = decodeUsageBatch(queue.Message{ID: util.New(), ActorID: util.New(), Payload: raw}); err == nil {
				t.Fatal("invalid payload accepted")
			}
		})
	}
	for _, raw := range [][]byte{nil, {0xff}, []byte(`{"records":[]}`)} {
		if _, err := decodeUsageBatch(queue.Message{ID: util.New(), ActorID: util.New(), Payload: raw}); err == nil {
			t.Fatal("bad encoding accepted")
		}
	}
	b := valid()
	raw, _ := proto.Marshal(b)
	actor := util.New()
	got, err := decodeUsageBatch(queue.Message{ID: util.New(), ActorID: actor, Payload: raw})
	if err != nil || protocol.UUIDValue(got.NodeId) != actor || protocol.UUIDValue(got.Records[0].ConnectionId) != id {
		t.Fatalf("roundtrip=%v %v", got, err)
	}
}

func TestBinaryVPNStateValidation(t *testing.T) {
	for _, v := range []*commonproto.VPNState{{}, {FromMs: 2, ToMs: 1, Status: "active"}, {FromMs: 1, ToMs: 2}, {NodeId: protocol.ToProtoUUID(util.New()), FromMs: 1, ToMs: 2, Status: "active"}} {
		raw, _ := proto.Marshal(v)
		if _, err := decodeVPNState(queue.Message{ActorID: util.New(), Payload: raw}); err == nil {
			t.Fatal("invalid VPN interval accepted")
		}
	}
	if _, err := decodeVPNState(queue.Message{ActorID: util.New(), Payload: []byte{0xff}}); err == nil {
		t.Fatal("corrupt VPN payload accepted")
	}
}
