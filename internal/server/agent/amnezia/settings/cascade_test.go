package amneziasettings

import (
	"fmt"
	"laz/internal/server/common/model"
	"strings"
	"testing"
)

func TestCascadeClientPreservesProtocolAndDisablesAutomaticRouting(t *testing.T) {
	c := completeNodeConfig()
	raw, err := CascadeClient(c, model.AmneziaWGConnectionMaterial{ClientPrivateKey: "private", PresharedKey: "psk", AssignedIPv4: "10.8.1.2"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Table", "off", "FwMark", "0x40000000", "::/0", "I5", "<r 55>", "PrivateKey", "PresharedKey", "51820", fmt.Sprintf("# LazGate exit MTU = %d", c.MTU)} {
		if !strings.Contains(raw, want) {
			t.Fatalf("missing %s: %s", want, raw)
		}
	}
	if strings.Contains(raw, "DNS") {
		t.Fatal("outgoing link changed the host resolver")
	}
}
