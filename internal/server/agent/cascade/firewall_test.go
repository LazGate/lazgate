package cascade

import (
	"context"
	"strings"
	"testing"

	"laz/internal/common/firewall"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
)

const testUFWConfigChecksums = `--- config
0000000000000000000000000000000000000000000000000000000000000000  /etc/default/ufw
0000000000000000000000000000000000000000000000000000000000000000  /etc/ufw/ufw.conf
0000000000000000000000000000000000000000000000000000000000000000  /etc/ufw/before.rules
0000000000000000000000000000000000000000000000000000000000000000  /etc/ufw/after.rules
`

func TestCascadeUFWUsesEndpointSpecificOutgoingAllowance(t *testing.T) {
	target := util.New()
	operation := operations.CascadeUpdate{NodeID: util.New(), ExecutionNodeID: target}
	for _, test := range []struct {
		name, outputPolicy, rule, errorText string
	}{
		{name: "default allow", outputPolicy: "ACCEPT"},
		{name: "narrow allow under deny", outputPolicy: "DROP", rule: "-A ufw-user-output -d 192.0.2.14/32 -p udp --dport 8443 -j ACCEPT\n"},
		{name: "wrong UDP port", outputPolicy: "DROP", rule: "-A ufw-user-output -d 192.0.2.14/32 -p udp --dport 443 -j ACCEPT\n", errorText: "udp/8443"},
		{name: "explicit deny under allow", outputPolicy: "ACCEPT", rule: "-A ufw-user-output -d 192.0.2.14/32 -p udp --dport 8443 -j DROP\n", errorText: "DROP"},
	} {
		t.Run(test.name, func(t *testing.T) {
			probedDNS := false
			service := Service{
				Execute: func(_ context.Context, id util.UUID, script string) (string, error) {
					if id != target {
						t.Fatalf("checked wrong cascade participant: %s", id)
					}
					switch script {
					case firewall.InspectUFWPolicy:
						return "UFW: active\nGLOBAL6: no\nIPV6: no\n" + testUFWConfigChecksums + "--- live4\n-P INPUT DROP\n-P FORWARD DROP\n-P OUTPUT " + test.outputPolicy +
							"\n" + test.rule + "--- saved4\n*filter\n" + test.rule + "COMMIT\n--- end\n", nil
					case "LC_ALL=C getent ahosts 'exit.example'":
						probedDNS = true
						return "192.0.2.14 STREAM exit.example\n192.0.2.14 DGRAM\n", nil
					default:
						t.Fatalf("unexpected operation: %q", script)
						return "", nil
					}
				},
			}
			err := service.checkTunnelEgress(context.Background(), operation, "exit.example", 8443)
			if !probedDNS {
				t.Fatal("endpoint did not use source host DNS")
			}
			if test.errorText == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), test.errorText) || !strings.Contains(err.Error(), "192.0.2.14") {
				t.Fatalf("expected endpoint-specific conflict %q, got %v", test.errorText, err)
			}
		})
	}
}
