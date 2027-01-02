package linuxsettings

import (
	"context"
	"encoding/json"
	"errors"
	"laz/internal/common/util"
	"strings"
	"testing"
)

func TestProtectedPlan(t *testing.T) {
	for _, test := range []struct {
		name, failed, receipt string
		want                  error
	}{
		{"ok", "", "", nil}, {"agent", "verify", "restored", ErrRejected}, {"transport", "status", "", ErrUnconfirmed},
		{"lost confirm", "commit", "confirmed", nil}, {"lost begin", "begin", "restored", ErrRejected},
	} {
		t.Run(test.name, func(t *testing.T) {
			var order []string
			var op string
			run := func(ctx context.Context, s string) (string, error) {
				args := strings.Fields(s)
				action := args[2]
				if op == "" {
					op = args[3]
				} else if args[3] != op {
					t.Fatal("different operation")
				}
				order = append(order, action)
				if action == test.failed {
					return "", errors.New("connection closed")
				}
				return `{"status":"` + map[string]string{"begin": "armed", "status": "applied", "commit": "confirmed", "rollback": test.receipt}[action] + `"}`, nil
			}
			verify := func(context.Context) error {
				order = append(order, "verify")
				if test.failed == "verify" {
					return errors.New("agent unavailable")
				}
				return nil
			}
			p := Plan{Interface: "eth0", Snapshot: json.RawMessage(`{}`), Confirmed: true, Changes: map[string]map[string]any{"napi": {"gro_flush_timeout": 10000}}}
			_, err := Apply(t.Context(), run, verify, util.New(), p)
			if !errors.Is(err, test.want) {
				t.Fatal(order, err)
			}
			if test.failed == "" && strings.Join(order, " ") != "begin status verify commit" {
				t.Fatal(order)
			}
			if test.failed != "" && order[len(order)-1] != "rollback" {
				t.Fatal(order)
			}
		})
	}
}
func TestNeverApplyWithoutConsent(t *testing.T) {
	for _, p := range []Plan{{}, {Interface: "eth0", Snapshot: json.RawMessage(`{}`), Disable: true}, {Confirmed: true, Interface: "eth0", Snapshot: json.RawMessage(`{}`)}} {
		if _, err := Apply(t.Context(), nil, nil, util.New(), p); !errors.Is(err, ErrRejected) {
			t.Fatal(err)
		}
	}
}
