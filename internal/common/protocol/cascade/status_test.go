package cascade

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReadGeoStatus(t *testing.T) {
	root := t.TempDir()
	want := GeoStatus{Checked: time.Now().UTC(), Next: time.Now().UTC().Add(time.Hour), Failures: 1, Error: "HTTP 503"}
	raw, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, GeoStateFile)
	if err := os.WriteFile(path, raw, 0644); err != nil {
		t.Fatal(err)
	}
	got, err := ReadGeoStatus(root)
	if err != nil || got != want {
		t.Fatal(got, err)
	}
	for _, bad := range []string{`{}`, `{"next":"2026-12-01T00:00:00Z","failures":-1}`, string(raw) + ` {}`, `{"unknown":true}`, strings.Repeat(" ", 64<<10) + string(raw)} {
		if err := os.WriteFile(path, []byte(bad), 0644); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadGeoStatus(root); err == nil {
			t.Fatal("invalid status accepted")
		}
	}
}
