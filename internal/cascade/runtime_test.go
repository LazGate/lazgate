package cascade

import (
	"context"
	"encoding/json"
	"errors"
	"google.golang.org/protobuf/proto"
	"laz/generated/cascadegeo"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func putJSON(t *testing.T, path string, value any) {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T) (Runtime, string) {
	t.Helper()
	root := t.TempDir()
	target := filepath.Join(root, "participant.json")
	putJSON(t, target, Participant{Version: 1, Source: LinuxSource{Name: "amnezia", Interface: "awg0", Policy: Policy{Default: Tunnel, Rules: []Rule{{Kind: Country, Values: []string{"NL"}, Action: Direct}}}}})
	if err := os.Symlink("participant.json", filepath.Join(root, "awg0.conf")); err != nil {
		t.Fatal(err)
	}
	raw := geoFixture(t, 192)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(raw) }))
	t.Cleanup(server.Close)
	return Runtime{Directory: root, GeoURL: server.URL}, target
}

func geoFixture(t *testing.T, first byte) []byte {
	t.Helper()
	raw, err := proto.Marshal(&cascadegeo.GeoIPList{Entry: []*cascadegeo.GeoIP{{CountryCode: "NL", Cidr: []*cascadegeo.CIDR{{Ip: []byte{first, 0, 2, 0}, Prefix: 24}, {Ip: []byte{0x20, 1, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}, Prefix: 32}}}}})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestCollectAndBootApplyAreIndependent(t *testing.T) {
	r, target := fixture(t)
	calls := 0
	r.Run = func(context.Context, string) error { calls++; return nil }
	path, err := r.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatal("collect modified kernel state")
	}
	if _, err = os.Stat(filepath.Join(r.root(), "conf.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("collect changed active config", err)
	}
	s, _, err := loadSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.Sources[0].Policy.Rules[0].Kind != Network || len(s.Sources[0].Policy.Rules[0].Values) != 2 {
		t.Fatal(s)
	}
	if err = os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err = os.RemoveAll(filepath.Join(r.root(), "countries")); err != nil {
		t.Fatal(err)
	}
	if err = r.Apply(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	if err = r.Apply(context.Background(), filepath.Join(r.root(), "conf.json")); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatal(calls)
	}
}

func TestUpdateKeepsLockUntilPromotion(t *testing.T) {
	r, _ := fixture(t)
	r.Run = func(ctx context.Context, _ string) error {
		if _, err := os.Stat(filepath.Join(r.root(), "conf.json")); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("promoted before apply", err)
		}
		short, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
		defer cancel()
		if _, err := (Runtime{Directory: r.root()}).Collect(short); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal("lock released between phases", err)
		}
		return nil
	}
	path, err := r.Update(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if path != filepath.Join(r.root(), "conf.json") {
		t.Fatal(path)
	}
	if _, _, err = loadSnapshot(path); err != nil {
		t.Fatal(err)
	}
}

func TestApplyFailurePreservesPrevious(t *testing.T) {
	for _, rollbackFails := range []bool{false, true} {
		t.Run(map[bool]string{false: "restored", true: "guarded"}[rollbackFails], func(t *testing.T) {
			r, _ := fixture(t)
			current := filepath.Join(r.root(), "conf.json")
			putJSON(t, current, Snapshot{Version: 1, Sources: []LinuxSource{}})
			before, _ := os.ReadFile(current)
			calls := 0
			r.Run = func(_ context.Context, script string) error {
				calls++
				after, _ := os.ReadFile(current)
				if string(after) != string(before) {
					t.Fatal("overwrote last good snapshot")
				}
				if calls == 1 || (calls == 2 && rollbackFails) {
					return errors.New("test apply error")
				}
				if calls == 3 && !strings.Contains(script, "-i awg0 -j DROP") {
					t.Fatal("missing traffic guard")
				}
				return nil
			}
			_, err := r.Update(context.Background())
			if err == nil {
				t.Fatal("expected failure")
			}
			want := 2
			if rollbackFails {
				want = 3
			}
			if calls != want {
				t.Fatal(calls)
			}
		})
	}
}

func TestCollectRejectsInvalidInputWithoutApply(t *testing.T) {
	for _, invalid := range []string{`{"version":2}`, `{"version":1,"unknown":true}`, `{} {}`} {
		r, target := fixture(t)
		if err := os.WriteFile(target, []byte(invalid), 0600); err != nil {
			t.Fatal(err)
		}
		r.Run = func(context.Context, string) error { t.Fatal("invalid config applied"); return nil }
		if _, err := r.Update(context.Background()); err == nil {
			t.Fatal("invalid config accepted")
		}
	}
}

func TestTransportRollbackRestoresPreviousPolicyWithSameMark(t *testing.T) {
	r := Runtime{Directory: t.TempDir()}
	current := filepath.Join(r.root(), "conf.json")
	source := LinuxSource{Name: "masque", Interface: "masque0", LocalUser: "masque", Policy: Policy{Default: Tunnel}}
	putJSON(t, current, Snapshot{Version: SchemaVersion, Sources: []LinuxSource{source}})
	source.Policy.Default = Direct
	candidate := filepath.Join(r.root(), "candidate.json")
	putJSON(t, candidate, Snapshot{Version: SchemaVersion, Sources: []LinuxSource{source}})

	var scripts []string
	r.Run = func(_ context.Context, script string) error {
		scripts = append(scripts, script)
		if len(scripts) == 1 {
			return errors.New("injected policy rule failure")
		}
		return nil
	}
	ctx := context.Background()
	if err := r.Apply(ctx, candidate); err == nil || !strings.Contains(err.Error(), "previous configuration restored") {
		t.Fatalf("missing rollback result: %v", err)
	}
	snapshot, _, err := loadSnapshot(current)
	if err != nil || len(snapshot.Sources) != 1 || snapshot.Sources[0].Policy.Default != Tunnel {
		t.Fatalf("previous policy changed: %v, %v", snapshot, err)
	}
	if len(scripts) != 2 || !strings.Contains(scripts[0], "-A LZC_S0 -j ACCEPT") ||
		!strings.Contains(scripts[1], "-A LZC_S0 -j LZC_TUNNEL") {
		t.Fatal("rollback did not restore the previous policy")
	}
	if err = r.Apply(ctx, candidate); err != nil {
		t.Fatal(err)
	}
	snapshot, _, err = loadSnapshot(current)
	if err != nil || len(snapshot.Sources) != 1 || snapshot.Sources[0].Policy.Default != Direct {
		t.Fatalf("retry did not publish the candidate: %v, %v", snapshot, err)
	}
	for i, script := range scripts {
		if strings.Contains(script, "--ctdir REPLY") ||
			!strings.Contains(script, "-A LZC_OUT -m mark --mark 0x40000000/0x40000000 -j RETURN") ||
			!strings.Contains(script, "-A LZC_GUARD_OUT -m mark --mark 0x40000000/0x40000000 -j RETURN") {
			t.Fatalf("apply %d used different transport rules", i+1)
		}
	}
}
