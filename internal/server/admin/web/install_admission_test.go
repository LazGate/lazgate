package web

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"laz/internal/common/util"
	"laz/internal/server/agent/preflight"
)

func TestInstallationAdmission(t *testing.T) {
	for _, scenario := range []string{"valid", "expired", "changed", "protocol", "replayed", "failed", "forged"} {
		t.Run(scenario, func(t *testing.T) {
			a := &App{}
			request := httptest.NewRequest("POST", "/nodes/install-hysteria2?check=1", nil)
			response := httptest.NewRecorder()
			input := map[string]any{"ssh_host": "192.0.2.1", "port": 443}
			a.saveInstallationCheck(response, request, preflight.Report{OK: scenario != "failed"}, input)
			var body struct {
				CheckID util.UUID `json:"check_id"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			request = httptest.NewRequest("POST", "/nodes/install-hysteria2", nil)
			if scenario == "expired" {
				entry := a.installAdmissions.entries[body.CheckID]
				entry.Expires = time.Now().Add(-time.Second)
				a.installAdmissions.entries[body.CheckID] = entry
			}
			if scenario == "changed" {
				input["port"] = 444
			}
			if scenario == "protocol" {
				request.URL.Path = "/nodes/install-masque"
			}
			if scenario == "forged" {
				body.CheckID = util.New()
			}
			request.Header.Set("X-Lazgate-Installation-Check", body.CheckID.String())
			if scenario == "replayed" && !a.acceptInstallationCheck(httptest.NewRecorder(), request, input) {
				t.Fatal("first admission failed")
			}
			ok := a.acceptInstallationCheck(httptest.NewRecorder(), request, input)
			if ok != (scenario == "valid") {
				t.Fatalf("admitted=%v", ok)
			}
		})
	}
}
