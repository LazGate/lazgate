package masque

import (
	"context"
	pb "laz/generated/nodeproto/masque"
	"laz/internal/common/protocol"
	"laz/internal/common/util"
	"testing"
)

func TestConfigurationRejectsWrongNodeAndMissingSettings(t *testing.T) {
	id := util.New()
	c := configuration{nodeID: id}
	for _, command := range []*pb.EditServerConfig{nil, {}, {NodeId: protocol.ToProtoUUID(util.New()), Revision: 1, ServerConfig: &pb.ServerConfig{}}, {NodeId: protocol.ToProtoUUID(id), Revision: 1}} {
		if result := c.EditServerConfig(context.Background(), command); result.Status != "rejected" || result.Error == "" {
			t.Fatal(result)
		}
	}
}
