package web

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"testing"

	digest "laz/internal/common/digest"
	hy2config "laz/internal/common/protocol/hysteria/config"
	hy2masquerade "laz/internal/common/protocol/hysteria/masquerade"
	hysteriasettings "laz/internal/server/agent/hysteria/settings"
	"laz/internal/server/common/model"
	store "laz/internal/server/storage"
)

func TestHysteriaFileUploadZIPDeleteAndSecretFreeMetadata(t *testing.T) {
	raw, err := store.OpenSQLite(t.TempDir() + "/db")
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	st, err := store.WrapSecrets(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	app := &App{store: st}
	upload := func(field, name string, data []byte) *httptest.ResponseRecorder {
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		part, err := w.CreateFormFile(field, name)
		if err != nil {
			t.Fatal(err)
		}
		part.Write(data)
		w.Close()
		r := httptest.NewRequest("POST", "/", &body)
		r.Header.Set("Content-Type", w.FormDataContentType())
		response := httptest.NewRecorder()
		app.hysteriaFiles(response, r)
		return response
	}
	bundle, err := hy2masquerade.Build([]hy2masquerade.File{{Path: "index.html", Data: []byte("private-test-content")}, {Path: "css/site.css", Data: []byte("body{}")}})
	if err != nil {
		t.Fatal(err)
	}
	response := upload("archive", "site.zip", bundle.Archive)
	if response.Code != 200 {
		t.Fatalf("%d %s", response.Code, response.Body.String())
	}
	if strings.Contains(response.Body.String(), "private-test-content") || strings.Contains(response.Body.String(), "archive") {
		t.Fatal("upload returned file content")
	}
	var manifest hy2masquerade.Manifest
	if err = json.Unmarshal(response.Body.Bytes(), &manifest); err != nil {
		t.Fatal(err)
	}
	if len(manifest.Files) != 2 || manifest.ID != bundle.Manifest.ID {
		t.Fatal("bad manifest")
	}
	if manifest.ID != digest.Sum256(bundle.Archive) {
		t.Fatal("file-set identifier must remain the archive SHA-256 checksum")
	}
	stored, err := raw.GetHysteriaFileSet(manifest.ID)
	if err != nil || !strings.HasPrefix(stored.Archive, "enc:v1:") {
		t.Fatal("archive not encrypted")
	}
	body, _ := json.Marshal(map[string]any{"source_id": manifest.ID, "remove_paths": []string{"css/site.css"}})
	r := httptest.NewRequest("POST", "/", bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	app.hysteriaFiles(response, r)
	if response.Code != 200 {
		t.Fatalf("%d %s", response.Code, response.Body.String())
	}
	var next hy2masquerade.Manifest
	json.Unmarshal(response.Body.Bytes(), &next)
	if len(next.Files) != 1 || next.ID == manifest.ID {
		t.Fatal("file removal did not create a new set")
	}
	original, _ := st.GetHysteriaFileSetManifest(manifest.ID)
	if !strings.Contains(original, "css/site.css") {
		t.Fatal("source set was modified")
	}
	if response := upload("files", "../index.html", []byte("bad")); response.Code != 400 {
		t.Fatal("unsafe filename accepted")
	}
	if response := upload("files", "index.html", []byte("individual")); response.Code != 200 {
		t.Fatalf("individual upload: %s", response.Body.String())
	}
	if response := upload("archive", "bad.zip", []byte("not zip")); response.Code != 400 {
		t.Fatal("bad ZIP accepted")
	}
	draft := upload("files", "about.html", []byte("draft without index"))
	if draft.Code != 200 {
		t.Fatal("draft upload without index rejected")
	}
	var draftManifest hy2masquerade.Manifest
	if err := json.Unmarshal(draft.Body.Bytes(), &draftManifest); err != nil {
		t.Fatal(err)
	}
	node, err := st.CreateNode(model.Node{Name: "H2", Type: model.NodeTypeNativeHy2})
	if err != nil {
		t.Fatal(err)
	}
	settings := hy2config.Defaults()
	snapshot, _ := json.Marshal(settings)
	config, err := st.CreateHysteria2NodeConfig(model.Hysteria2NodeConfig{NodeID: node.ID, EndpointHost: "h2.example.com", SettingsJSON: string(snapshot)})
	if err != nil {
		t.Fatal(err)
	}
	settings.Masquerade.Type = "file"
	badSave, _ := json.Marshal(hysteriasettings.Input{Version: config.ConfigVersionMS, EndpointHost: config.EndpointHost, EndpointPort: config.EndpointPort, FileSetID: draftManifest.ID, Settings: settings})
	saveResponse := httptest.NewRecorder()
	app.hysteriaSettings(saveResponse, httptest.NewRequest("PUT", "/", bytes.NewReader(badSave)), node.ID)
	if saveResponse.Code != 400 || !strings.Contains(saveResponse.Body.String(), "index.html") {
		t.Fatalf("missing entrypoint accepted: %d %s", saveResponse.Code, saveResponse.Body.String())
	}
	unchanged, _ := st.GetHysteria2NodeConfig(node.ID)
	if unchanged.ConfigVersionMS != config.ConfigVersionMS {
		t.Fatal("invalid save changed the config")
	}
	body, _ = json.Marshal(map[string]any{"source_id": manifest.ID, "remove_paths": []string{"index.html"}})
	r = httptest.NewRequest("POST", "/", bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	app.hysteriaFiles(response, r)
	if response.Code != 200 {
		t.Fatal("deleting index from draft rejected", response.Body.String())
	}
}

func TestHysteriaFileSourceRejectsInvalidHashes(t *testing.T) {
	app := &App{}
	for _, source := range []string{"bad", "10000000-0000-4000-8000-000000000001", strings.Repeat("0", 64)} {
		body, err := json.Marshal(map[string]any{"source_id": source, "remove_paths": []string{"index.html"}})
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "/", bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		app.hysteriaFiles(w, r)
		if w.Code != 400 {
			t.Fatalf("source %q: %d", source, w.Code)
		}
	}
}
