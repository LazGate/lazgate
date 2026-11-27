package amnezia

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"laz/internal/common/util"
	"laz/internal/server/agent/amnezia/native"
	"laz/internal/server/common/model"
)

func TestHandoffStopsAtFailureAndCanResume(t *testing.T) {
	markers := []string{"test \"$(cat /var/lib/lazgate-amnezia-agent/provision/exit-code)\" = 0", "if [ ! -f /var/lib/lazgate-amnezia-agent/provision/handed-off ]", "systemctl start awg-quick@awg0", "if [ ! -s /var/lib/lazgate-amnezia-agent/awg/awg0.conf ]", "ExecStartPost=/usr/bin/awg syncconf", "sudo -n cat /etc/amnezia/amneziawg/awg0.conf"}
	for failAt := range markers {
		t.Run(fmt.Sprint(failAt), func(t *testing.T) {
			calls := 0
			failure := errors.New("SSH disconnected")
			client := native.New(native.Options{Execute: func(_ context.Context, script string) (string, error) {
				if calls >= len(markers) || !strings.Contains(script, markers[calls]) {
					t.Fatalf("unexpected handoff command %d: %s", calls, script)
				}
				index := calls
				calls++
				if index == failAt {
					return "", failure
				}
				return "[Interface]\nAddress = 10.8.1.1/24\nListenPort = 51820\n", nil
			}})
			input := native.InterfaceOptions{ListenPort: 51820, Subnet: "10.8.1.0/24"}
			if _, err := handoff(context.Background(), client, input); !errors.Is(err, failure) || calls != failAt+1 {
				t.Fatalf("continued after failure: calls=%d err=%v", calls, err)
			}
			calls = 0
			client = native.New(native.Options{Execute: func(_ context.Context, script string) (string, error) {
				if !strings.Contains(script, markers[calls]) {
					t.Fatalf("unexpected resumed command %d", calls)
				}
				calls++
				return "[Interface]\nAddress = 10.8.1.1/24\nListenPort = 51820\n", nil
			}})
			if raw, err := handoff(context.Background(), client, input); err != nil || !raw.Matches("10.8.1.1/24", 51820) || calls != len(markers) {
				t.Fatalf("resume: %+v %v calls=%d", raw, err, calls)
			}
		})
	}
}

func TestMalformedHandoffPreservesFailedImportState(t *testing.T) {
	nodeID := util.MustParse("6e6f6465-2d31-0000-0000-000000000000")
	installer := &Installer{awgExecute: func(context.Context, AWGState, string) (string, error) { return "malformed INI", nil }}
	state := AWGState{Deadline: time.Now().Add(time.Minute), Config: model.AmneziaWGNodeConfig{ServerPrivateKey: "previous"}}
	state.Identity.NodeID = nodeID
	state.Input.OutgoingIPv6 = "off"
	result, err := installer.ExecuteAWGStep(context.Background(), "awg.install.handoff", state)
	if err == nil || result.State.Config.NodeID != nodeID || result.State.Config.ServerPrivateKey != "" {
		t.Fatalf("failed import state changed: %+v %v", result.State.Config, err)
	}
}
