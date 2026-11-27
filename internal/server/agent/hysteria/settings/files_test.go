package hysteriasettings

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	digest "laz/internal/common/digest"
	hy2config "laz/internal/common/protocol/hysteria/config"
	hy2masquerade "laz/internal/common/protocol/hysteria/masquerade"
)

type manifestStore string

func (s manifestStore) GetHysteriaFileSetManifest(digest.SHA256) (string, error) {
	return string(s), nil
}

func TestIndexRequiredOnSaveNotDraftCreation(t *testing.T) {
	for _, name := range []string{"index.html", "site/index.html", "INDEX.HTML", "about.html"} {
		t.Run(name, func(t *testing.T) {
			bundle, err := hy2masquerade.Build([]hy2masquerade.File{{Path: name, Data: []byte("draft")}})
			if err != nil {
				t.Fatal("draft rejected", err)
			}
			raw, _ := json.Marshal(bundle.Manifest)
			st := manifestStore(raw)
			fileSetID := bundle.Manifest.ID
			c := hy2config.Defaults()
			c.Masquerade.Type = "file"
			err = PrepareFiles(st, fileSetID, &c)
			if name == "index.html" {
				if err != nil {
					t.Fatal(err)
				}
				if c.Masquerade.Dir != filepath.Join(hy2masquerade.ManagedDirectory, fileSetID.String()) {
					t.Fatalf("file-set hash directory=%s", c.Masquerade.Dir)
				}
			} else if !errors.Is(err, hy2masquerade.ErrMissingIndex) {
				t.Fatalf("missing index accepted: %v", err)
			}
			c.Masquerade.Type = "off"
			if err := PrepareFiles(st, fileSetID, &c); err != nil {
				t.Fatal("inactive draft blocked save", err)
			}
		})
	}
	c := hy2config.Defaults()
	c.Masquerade.Type = "file"
	if err := PrepareFiles(manifestStore("{}"), digest.SHA256{}, &c); !errors.Is(err, hy2masquerade.ErrMissingIndex) {
		t.Fatal("empty draft accepted")
	}
}
