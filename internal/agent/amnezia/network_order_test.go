package amnezia

import (
	"context"
	"errors"
	pb "laz/generated/nodeproto/agentcommon"
	"laz/internal/agent/amnezia/native"
	agentcommon "laz/internal/agent/common"
	command "laz/internal/agent/common/command"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type commandRunnerFunc func(context.Context, []string, []byte, int) (command.Result, error)

func (f commandRunnerFunc) Run(ctx context.Context, args []string, input []byte, limit int) (command.Result, error) {
	return f(ctx, args, input, limit)
}

func TestConfigurationOrderAndFailureBoundaries(t *testing.T) {
	stages := []string{"interface", "address", "rules", "remove-address", "firewall", "prune", "snapshot", "save"}
	for _, failure := range append([]string{""}, stages...) {
		t.Run("fail-"+failure, func(t *testing.T) {
			host := filepath.Join(t.TempDir(), "boot.conf")
			if err := os.WriteFile(host, []byte("[Interface]\nAddress = 10.8.0.1/24\n"), 0600); err != nil {
				t.Fatal(err)
			}
			snapshot := snapshotFixture(t)
			var visited []string
			injected := errors.New("injected command failure")
			event := func(stage string) error {
				if len(visited) == 0 || visited[len(visited)-1] != stage {
					visited = append(visited, stage)
				}
				if failure == stage {
					return injected
				}
				return nil
			}
			run := commandRunnerFunc(func(_ context.Context, args []string, _ []byte, _ int) (command.Result, error) {
				text := strings.Join(args, " ")
				stage := ""
				switch {
				case args[0] == "sysctl":
					return command.Result{Stdout: "0\n"}, nil
				case args[0] == "sh":
					stage = "interface"
				case strings.Contains(text, "ip address replace"):
					stage = "address"
				case strings.Contains(text, "ip address del"):
					stage = "remove-address"
				case strings.Contains(text, "ip -4 -o address show"):
					return command.Result{Stdout: "10.8.0.1/24"}, nil
				case slices.Contains(args, "-C") || slices.Contains(args, "-I"):
					stage = "rules"
				case slices.Contains(args, "-S"):
					stage = "prune"
					data, err := os.ReadFile(host)
					if err != nil || !strings.Contains(string(data), "10.8.1.1/24") || !strings.Contains(string(data), "--restore-firewall") {
						t.Fatal("prune ran before boot configuration was persisted")
					}
				case slices.Contains(args, "showconf"):
					stage = "snapshot"
				case slices.Contains(args, "save"):
					stage = "save"
					if !strings.Contains(readSnapshot(t, snapshot), "ListenPort = 51900") {
						t.Fatal("save ran before native snapshot was persisted")
					}
				default:
					t.Fatalf("unexpected command %v", args)
				}
				return command.Result{Stdout: "[Interface]\nListenPort = 51900\n"}, event(stage)
			})
			vpn := newTestVPN(native.Options{ConfigPath: snapshot, BootConfigPath: host, Runtime: command.New(command.WithRunner(run)), FirewallExecutor: func(context.Context, []string, []byte) error { return event("firewall") }})
			cfg := Configuration{InterfaceConfig: native.InterfaceConfig{PrivateKey: "private", HeaderProtectionKey: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAE=", ListenPort: 51900, S1: 12, S2: 12, S3: 12, S4: 12}, Address: "10.8.1.1/24", ProtectInternal: true}
			err := vpn.SetInterfaceConfig(context.Background(), cfg)
			end := len(stages)
			if failure != "" {
				end = slices.Index(stages, failure) + 1
			}
			if !slices.Equal(visited, stages[:end]) {
				t.Fatalf("order %v want %v", visited, stages[:end])
			}
			if failure == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), injected.Error()) {
				t.Fatalf("lost failure: %v", err)
			}
			phase := pb.ServerConfigFailure_APPLY_NETWORK
			switch failure {
			case "interface":
				phase = pb.ServerConfigFailure_APPLY_INTERFACE
			case "snapshot":
				phase = pb.ServerConfigFailure_SAVE_RUNTIME
			case "save":
				phase = pb.ServerConfigFailure_SAVE_BOOT
			}
			if got := agentcommon.ConfigFailure(pb.ServerConfigFailure_VALIDATE, 51900, err).GetPhase(); got != phase {
				t.Fatalf("phase %v want %v", got, phase)
			}
		})
	}
}
