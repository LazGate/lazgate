package hysteria

import (
	"context"
	"encoding/json"
	"errors"
	pb "laz/generated/nodeproto/agentcommon"
	agentcommon "laz/internal/agent/common"
	"laz/internal/agent/hysteria/native"
	"os"
	"path/filepath"
	"strings"
	"testing"

	hy2config "laz/internal/common/protocol/hysteria/config"
	hy2web "laz/internal/common/managedweb"
)

func TestApplyPreservesIntegrationAndRollsBackOnRestartFailure(t *testing.T) {
	for _, test := range []struct {
		name                                              string
		fail, managed, routeFail, resume, cancel, corrupt bool
	}{
		{name: "apply"}, {name: "cancel during restart", fail: true, cancel: true}, {name: "rollback", fail: true},
		{name: "managed", managed: true}, {name: "managed rollback", managed: true, fail: true},
		{name: "route rollback", managed: true, routeFail: true},
		{name: "resume interrupted apply", managed: true, fail: true, resume: true},
		{name: "resume with corrupt current YAML", fail: true, resume: true, corrupt: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			fail := test.fail || test.routeFail
			applyCtx, cancelApply := context.WithCancel(context.Background())
			defer cancelApply()
			path := filepath.Join(t.TempDir(), "config.yaml")
			original := []byte("listen: :443\nauth:\n  type: http\n  http:\n    url: http://127.0.0.1:28262/auth\ntrafficStats:\n  secret: private-stats\nacme:\n  domains: [old.example.com]\n  email: owner@example.com\n")
			if err := os.WriteFile(path, original, 0600); err != nil {
				t.Fatal(err)
			}
			if test.resume {
				if err := os.WriteFile(path+".lazgate-settings-previous", original, 0600); err != nil {
					t.Fatal(err)
				}
				current := []byte(strings.ReplaceAll(string(original), "old.example.com", "interrupted.example.com"))
				if test.corrupt {
					current = []byte("[broken YAML")
				}
				if err := os.WriteFile(path, current, 0600); err != nil {
					t.Fatal(err)
				}
			}
			opts := native.Options{ConfigPath: path, ServiceName: "hysteria-server"}
			restarts := 0
			opts.WebPresent = func() (bool, error) { return test.managed, nil }
			oldRoute := []byte("http://old.example.com {\n respond 404\n}\n")
			routeCalls, restores := 0, 0
			var r *localVPN
			opts.Run = func(ctx context.Context, name string, args ...string) ([]byte, error) {
				if r.mu.TryLock() {
					r.mu.Unlock()
					t.Fatal("configuration or rollback ran without scenario mutex")
				}
				if name != "sudo" {
					t.Fatal("unexpected command", name, args)
				}
				switch args[0] {
				case "sh":
					if len(args) != 3 || args[1] != "-c" {
						t.Fatal(args)
					}
					switch args[2] {
					case hy2web.ProbeScript:
						return []byte("managed\n"), nil
					case hy2web.BackupScript:
						if test.resume {
							t.Fatal("overwrote persistent pre-crash route")
						}
						return oldRoute, nil
					case hy2web.ReadBackupScript:
						if !test.resume {
							t.Fatal("read backup for fresh apply")
						}
						return oldRoute, nil
					case hy2web.ClearBackupScript:
						return nil, nil
					case hy2web.RestoreScript(oldRoute):
						restores++
						return nil, nil
					default:
						routeCalls++
						if !strings.Contains(args[2], "http://new.example.com") {
							t.Fatal("missing new route")
						}
						if test.routeFail {
							return nil, errors.New("route failure")
						}
						return nil, nil
					}
				case "cat":
					return os.ReadFile(args[1])
				case "cp":
					raw, e := os.ReadFile(args[len(args)-2])
					if e != nil {
						return nil, e
					}
					return nil, os.WriteFile(args[len(args)-1], raw, 0600)
				case "install":
					raw, e := os.ReadFile(args[len(args)-2])
					if e != nil {
						return nil, e
					}
					return nil, os.WriteFile(args[len(args)-1], raw, 0600)
				case "mv":
					return nil, os.Rename(args[len(args)-2], args[len(args)-1])
				case "rm":
					return nil, os.Remove(args[len(args)-1])
				case "systemctl":
					if args[1] == "restart" {
						restarts++
						if restarts > 1 && ctx.Err() != nil {
							t.Fatal("rollback inherited canceled context")
						}
						if test.fail && restarts == 1 {
							if test.cancel {
								cancelApply()
								return nil, applyCtx.Err()
							}
							return nil, errors.New("simulated restart failure")
						}
					}
					return nil, nil
				}
				t.Fatalf("unexpected command %s %v", name, args)
				return nil, nil
			}
			r = &localVPN{Client: native.New(opts)}
			c := hy2config.Defaults()
			c.ListenPort = 8443
			c.Masquerade.Type = "string"
			c.Masquerade.Content = "Web mode test"
			raw, _ := json.Marshal(c)
			_, result := r.ApplyConfiguration(applyCtx, Configuration{EndpointHost: "new.example.com", SettingsJSON: raw})
			applied, e := os.ReadFile(path)
			if e != nil {
				t.Fatal(e)
			}
			if fail {
				if test.fail && agentcommon.ConfigFailure(pb.ServerConfigFailure_VALIDATE, 8443, result).GetPhase() != pb.ServerConfigFailure_RESTART {
					t.Fatalf("lost restart failure phase: %v", result)
				}
				wantRestarts := 2
				if test.routeFail {
					wantRestarts = 1
				}
				if result == nil || string(applied) != string(original) || restarts != wantRestarts {
					t.Fatalf("rollback failed: %+v %s", result, applied)
				}
			} else {
				if result != nil {
					t.Fatalf("apply failed: %+v", result)
				}
				for _, value := range []string{"private-stats", "owner@example.com", "new.example.com", "127.0.0.1:28262/auth", "maxIdleTimeout: 30s", ":8443"} {
					if !strings.Contains(string(applied), value) {
						t.Fatalf("lost %s: %s", value, applied)
					}
				}
				if test.managed {
					if !strings.Contains(string(applied), hy2web.HTTPAddress) || !strings.Contains(string(applied), "altPort: 28263") || strings.Contains(string(applied), "listenHTTPS: :443") {
						t.Fatal(string(applied))
					}
				} else if !strings.Contains(string(applied), "listenHTTP: :80") || !strings.Contains(string(applied), "listenHTTPS: :443") || strings.Contains(string(applied), "web_mode") {
					t.Fatalf("wrong native masquerade listeners: %s", applied)
				}
			}
			if test.managed {
				if routeCalls != 1 || (fail && restores != 1) || (!fail && restores != 0) {
					t.Fatalf("routes=%d restores=%d", routeCalls, restores)
				}
				if !fail {
					_, result = r.ApplyConfiguration(applyCtx, Configuration{EndpointHost: "new.example.com", SettingsJSON: raw})
					if result != nil || routeCalls != 2 || restarts != 1 {
						t.Fatalf("no-change routes not reconciled: %+v routes=%d restarts=%d", result, routeCalls, restarts)
					}
				}
			}
			if _, err := os.Stat(path + ".lazgate-settings-previous"); !os.IsNotExist(err) {
				t.Fatal("rollback artifact remains")
			}
		})
	}
}
