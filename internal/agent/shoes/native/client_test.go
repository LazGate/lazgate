package native

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	agentcommon "laz/internal/agent/common"
	"laz/internal/common/util"
)

func TestSnapshotValidation(t *testing.T) {
	id := util.New()
	row := fmt.Sprintf(`{"id":%q,"tx":0,"rx":150,"connections":0,"future":true}`, id)
	raw := fmt.Sprintf(`{"instance_id":%q,"certificate_expires_at":null,"users":[%s],"extra":{}}`, util.New(), row)
	for _, s := range []string{raw, strings.Replace(raw, row, "", 1), strings.Replace(raw, "null", "1800000000", 1)} {
		snapshot, err := decodeSnapshot([]byte(s))
		if err != nil || snapshot.InstanceID.IsZero() || snapshot.Users == nil {
			t.Fatal(err)
		}
	}
	for _, s := range []string{raw[:len(raw)-1], raw + raw,
		strings.Replace(raw, row, row+","+row, 1),
		strings.Replace(raw, "["+row+"]", "null", 1),
		strings.Replace(raw, "certificate_expires_at", "missing", 1),
		strings.Replace(raw, "instance_id", "missing", 1),
		strings.Replace(raw, id.String(), (util.UUID{}).String(), 1),
		strings.Replace(raw, `"rx":150`, `"rx":-1`, 1),
		strings.Replace(raw, `"rx":150`, `"rx":9223372036854775808`, 1),
		strings.Replace(raw, `"connections":0`, `"connections":2147483648`, 1),
		strings.Replace(raw, `"tx":0`, `"tx":null`, 1),
		strings.Replace(raw, `"tx":0,`, "", 1)} {
		if _, err := decodeSnapshot([]byte(s)); err == nil {
			t.Fatalf("invalid snapshot accepted: %s", s)
		}
	}
}

func TestUnixMethods(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "sh-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "sock")
	ctx := t.Context()
	var batches []int
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /health":
		case "GET /stats":
			fmt.Fprintf(w, `{"instance_id":%q,"users":[],"certificate_expires_at":null}`, util.New())
		case "POST /kick":
			var v struct {
				IDs []util.UUID `json:"ids"`
			}
			raw, err := io.ReadAll(r.Body)
			if err != nil || len(raw) > maxKickBytes || json.Unmarshal(raw, &v) != nil {
				t.Error("invalid kick")
			}
			batches = append(batches, len(v.IDs))
			w.WriteHeader(204)
		default:
			t.Errorf("unexpected %s", r.URL.Path)
		}
	})
	err = agentcommon.RunLocalUnixHTTP(ctx, path, handler, func(ctx context.Context) error {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0660 {
			return fmt.Errorf("socket mode: %v", err)
		}
		c := New(path)
		defer c.Close()
		if err = c.Health(ctx); err != nil {
			return err
		}
		if _, err = c.Stats(ctx); err != nil {
			return err
		}
		ids := make([]util.UUID, 2049)
		for i := range ids {
			ids[i] = util.New()
		}
		return c.Kick(ctx, ids)
	})
	if err != nil || fmt.Sprint(batches) != "[1024 1024 1]" {
		t.Fatal(err, batches)
	}
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("socket not removed")
	}
	if err = os.WriteFile(path, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	if agentcommon.RunLocalUnixHTTP(ctx, path, handler, func(context.Context) error { return nil }) == nil {
		t.Fatal("occupied socket")
	}
	if b, _ := os.ReadFile(path); string(b) != "existing" {
		t.Fatal("existing path removed")
	}
}
