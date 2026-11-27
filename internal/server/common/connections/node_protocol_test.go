package connections

import (
	"testing"

	"laz/internal/server/common/model"
)

func TestEnrollmentProtocolForNodeIncludesNativeAmneziaWG(t *testing.T) {
	tests := []struct {
		name string
		node model.Node
		want model.Protocol
	}{
		{name: "external integrations are unsupported", node: model.Node{Type: model.NodeType("amnezia_api")}, want: ""},
		{name: "native amneziawg", node: model.Node{Type: model.NodeTypeNativeAmneziaWG}, want: model.ProtocolAmneziaWG},
		{name: "native hysteria unchanged", node: model.Node{Type: model.NodeTypeNativeHy2}, want: model.ProtocolHysteria2},
		{name: "unknown", node: model.Node{Type: model.NodeType("unknown")}, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := EnrollmentProtocolForNode(tt.node); got != tt.want {
				t.Fatalf("expected %q, got %q", tt.want, got)
			}
		})
	}
}
