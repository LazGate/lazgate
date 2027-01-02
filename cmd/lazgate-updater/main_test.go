package main

import (
	"bytes"
	"context"
	"encoding/json"
	"laz/internal/common/digest"
	"laz/internal/common/util"
	"laz/internal/server/agent/updates"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLocalLargeScriptViaStdin(t *testing.T) {
	script := strings.Repeat("# fixture padding\n", 32768) + "printf '%s' 'local helper reached'\n"
	out, err := run(context.Background(), script)
	if err != nil || out != "local helper reached" {
		t.Fatalf("local launch failed (%d bytes): %q %v", len(script), out, err)
	}
	t.Logf("executed local root bridge input: %d bytes", len(script))
}

func TestLocalLaunchUsesConfiguredMirrorForDescriptorAndArtifacts(t *testing.T) {
	artifact := updates.Artifact{Name: "binary", SHA256: digest.Sum256([]byte("binary"))}
	versions := updates.Range{Min: "1.0.0", Max: "1.1.0"}
	release := updates.Release{Version: "v1.1.0", Schema: 1, ServerCompatibility: versions, AgentCompatibility: versions,
		Components: map[updates.Component]updates.ComponentRelease{updates.LazGate: {Version: "1.1.0", Steps: []updates.Migration{}, Stops: []string{"lazgate.service", "lazgate-updater.service"}, Sources: versions, Migrations: artifact, Binaries: map[string]updates.Artifact{"amd64": artifact}, UpdaterBinaries: map[string]updates.Artifact{"amd64": artifact}, Baselines: map[string][]string{"1.0.0": {}}}},
		Order:      []updates.Step{{Component: updates.LazGate, Action: "replace-updater"}, {Component: updates.LazGate, Action: "replace"}}}
	mirror := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/download/v1.1.0/release-v2.json" {
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode(release)
	}))
	defer mirror.Close()
	inventory := updates.Inventory{ServiceImpacts: map[string]map[string]string{"lazgate.service": {"lazgate.service": "active"}, "lazgate-updater.service": {"lazgate-updater.service": "active"}}, HostID: util.New(), Fingerprint: artifact.SHA256, Architecture: "amd64", Components: []updates.Installed{{Component: updates.LazGate, Version: "1.0.0"}}}
	plan, err := updates.Prepare(inventory, release, "1.0.0", true)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(updates.LocalRequest{Action: "launch", ID: plan.ID, Plan: &plan})
	launched := false
	handler := controlHandler(updates.Source{Base: mirror.URL + "/latest/download", Client: mirror.Client()}, func(_ context.Context, script string) (string, error) {
		if script == updates.InventoryScript() {
			raw, _ := json.Marshal(inventory)
			return string(raw), nil
		}
		launched = strings.Contains(script, mirror.URL+"/download/v1.1.0")
		return "{}", nil
	})
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("POST", "/control", bytes.NewReader(raw)))
	if w.Code != 200 || !launched {
		t.Fatal(w.Code, w.Body.String())
	}
}
