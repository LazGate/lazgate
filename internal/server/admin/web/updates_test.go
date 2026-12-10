package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"laz/internal/common/digest"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	admin "laz/internal/server/admin"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/updates"
	"laz/internal/server/common/model"
)

type reviewedCatalog struct {
	updates.CatalogStore
	release updates.Release
}

func (c reviewedCatalog) LoadCatalog(context.Context, string) (updates.Catalog, error) {
	return updates.Catalog{Releases: []updates.Release{c.release}, CheckedMS: 1}, nil
}

type reviewNodes struct {
	updates.Store
	node  model.Node
	agent util.UUID
}

func (n reviewNodes) ListNodesChecked() ([]model.Node, error) { return []model.Node{n.node}, nil }
func (n reviewNodes) GetActiveNodeInstance(util.UUID) (model.NodeInstance, error) {
	return model.NodeInstance{ID: n.node.ID}, nil
}
func (n reviewNodes) GetActiveAgentInstallation(util.UUID) (model.AgentInstallation, error) {
	return model.AgentInstallation{ID: n.agent}, nil
}
func (n reviewNodes) GetNodeRuntime(util.UUID) (model.NodeRuntime, error) {
	return model.NodeRuntime{AgentVersion: "1.0.0"}, nil
}

type reviewWebStore struct {
	Store
	node model.Node
}

func (s reviewWebStore) GetNode(util.UUID) (model.Node, error) { return s.node, nil }

type reviewJournal struct {
	operations.OperationJournal
	jobs  []operations.ReleaseOperation
	state string
}

func (j *reviewJournal) StartReleaseOperations(_ context.Context, jobs []operations.ReleaseOperation) error {
	j.jobs = jobs
	return nil
}
func (j *reviewJournal) GetOperation(context.Context, util.UUID) (operations.Operation, error) {
	return operations.Operation{State: j.state}, nil
}

func TestReviewedBatchUsesActualPanelBeforeLaunchingDependentHost(t *testing.T) {
	old, target := "1.0.0", "1.2.0"
	sources := updates.Range{Min: old, Max: target}
	artifact := updates.Artifact{Name: "artifact", SHA256: digest.Sum256([]byte("binary"))}
	panel := updates.ComponentRelease{Version: target, Steps: []updates.Migration{}, Stops: []string{"lazgate.service", "lazgate-updater.service"}, Sources: sources, Migrations: artifact, Binaries: map[string]updates.Artifact{"amd64": artifact}, Baselines: map[string][]string{old: {}}}
	agent := panel
	agent.Stops = []string{"lazgate-hysteria-agent.service"}
	agent.Uninstaller = &updates.Procedure{Version: "1.0.0", Artifact: artifact}
	panel.UpdaterBinaries = panel.Binaries
	release := updates.Release{Schema: 1, Version: target, AgentCompatibility: sources, ServerCompatibility: updates.Range{Min: target, Max: target},
		Components: map[updates.Component]updates.ComponentRelease{updates.LazGate: panel, updates.Hysteria: agent}, Order: []updates.Step{{Component: updates.LazGate, Action: "replace-updater"}, {Component: updates.LazGate, Action: "replace"}, {Component: updates.Hysteria, Action: "replace"}}}
	nodes := reviewNodes{node: model.Node{ID: util.New(), Name: "Berlin", Status: model.StatusActive}, agent: util.New()}
	local := updates.Inventory{ServiceImpacts: map[string]map[string]string{"lazgate.service": {"lazgate.service": "active"}, "lazgate-updater.service": {"lazgate-updater.service": "active"}}, HostID: util.New(), Fingerprint: artifact.SHA256, Architecture: "amd64", Components: []updates.Installed{{Component: updates.LazGate, Version: old}}}
	remote := updates.Inventory{ServiceImpacts: map[string]map[string]string{"lazgate-hysteria-agent.service": {"lazgate-hysteria-agent.service": "active"}}, HostRelease: old, HostID: util.New(), Fingerprint: artifact.SHA256, Architecture: "amd64", Components: []updates.Installed{{Component: updates.Hysteria, Version: old, InstallationID: nodes.agent}}}
	service := func(version string) *updates.Service {
		return &updates.Service{Catalog: reviewedCatalog{release: release}, ServerVersion: version, Store: nodes, RunRemote: func(_ context.Context, n util.UUID, _ string) (string, error) {
			inventory := remote
			if n.IsZero() {
				inventory = local
			}
			raw, e := json.Marshal(inventory)
			return string(raw), e
		}}
	}
	journal := &reviewJournal{}
	a := App{appName: "My VPN", updates: service(old), operations: journal, store: reviewWebStore{node: nodes.node}}
	post := func(body any, want int) []byte {
		t.Helper()
		raw, e := json.Marshal(body)
		if e != nil {
			t.Fatal(e)
		}
		r := httptest.NewRequest("POST", "/updates", bytes.NewReader(raw))
		w := httptest.NewRecorder()
		a.releaseUpdates(w, r.WithContext(admin.WithPrincipal(r.Context(), admin.Principal{IdentityID: util.New(), Permissions: admin.PermissionsForRole(admin.RoleOwner)})))
		if w.Code != want {
			t.Fatalf("status %d: %s", w.Code, w.Body.String())
		}
		return w.Body.Bytes()
	}
	choices := []updateChoice{{Version: target}, {NodeID: nodes.node.ID, Version: target}}
	post(map[string]any{"targets": choices[1:], "apply": true}, 409)
	post(map[string]any{"targets": []updateChoice{choices[0], choices[1], choices[1]}}, 409)
	var plans []updates.Plan
	if err := json.Unmarshal(post(map[string]any{"targets": choices}, 200), &plans); err != nil || len(plans) != 2 {
		t.Fatal(plans, err)
	}
	for i := range plans {
		choices[i].Plan = &plans[i]
	}
	remote.Fingerprint = digest.Sum256([]byte("changed inventory"))
	post(map[string]any{"targets": choices, "apply": true}, 409)
	if journal.jobs != nil {
		t.Fatal("unreviewed or incompatible plan launched")
	}
	remote.Fingerprint = artifact.SHA256
	post(map[string]any{"targets": choices, "apply": true}, 202)
	child := journal.jobs[1].Update
	if child.PanelOperation != plans[0].ID || child.PanelVersion != target {
		t.Fatal(child)
	}
	journal.state = "done"
	// Recreate the service as the newly installed panel process would.
	local.Components[0].Version = target
	h := operations.ReleaseUpdateHandler{Operations: journal, Service: service(target)}
	admission := child.Message(operations.ReleaseAdmission)
	inventory := h.Service.RunRemote
	h.Service.RunRemote = func(ctx context.Context, node util.UUID, script string) (string, error) {
		if !node.IsZero() {
			return "", errors.New("SSH disconnected")
		}
		return inventory(ctx, node, script)
	}
	r, e := h.Handle(t.Context(), admission)
	if e != nil || r.Status != queue.StatusFailed || len(r.Next) != 0 || !strings.Contains(r.PublicReason, "SSH disconnected") {
		t.Fatal(r, e)
	}
	retry, e := operations.PrepareContinuation("release.vps", admission, util.New(), time.Now())
	if e != nil || retry.Type != operations.ReleaseAdmission {
		t.Fatal(retry, e)
	}
	h.Service.RunRemote = inventory
	remote.Fingerprint = digest.Sum256([]byte("changed since admission"))
	r, e = h.Handle(t.Context(), retry)
	if e != nil || r.Status != queue.StatusFailed || len(r.Next) != 0 || !strings.Contains(r.PublicReason, "new plan") {
		t.Fatal(r, e)
	}
	remote.Fingerprint = artifact.SHA256
	r, e = h.Handle(t.Context(), retry)
	if e != nil || r.Status != queue.StatusApplied || len(r.Next) != 1 || r.Next[0].Type != operations.ReleaseLaunch {
		t.Fatal(r, e)
	}
	// An unpublished launch must pass admission again even if its pinned assets still exist.
	h.Service.Catalog = savedSummaryCatalog{}
	replay, err := operations.PrepareContinuation("release.vps", child.Message(operations.ReleaseNotStarted), util.New(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	r, e = h.Handle(t.Context(), replay)
	if e != nil || r.Status != queue.StatusFailed || len(r.Next) != 0 || !strings.Contains(r.PublicReason, "absent from the saved catalog") {
		t.Fatal(r, e)
	}

}

type savedSummaryCatalog struct{ updates.CatalogStore }

func (savedSummaryCatalog) LoadCatalog(context.Context, string) (updates.Catalog, error) {
	return updates.Catalog{CheckedMS: 12, Error: "private source address", Panel: updates.PanelSummary{Available: "0.1.7", Current: "0.1.5"}}, nil
}

func TestReleaseSummaryPermissions(t *testing.T) {
	a := App{updates: &updates.Service{Catalog: savedSummaryCatalog{}}}
	for _, role := range []admin.Role{admin.RoleAdmin, admin.RoleViewer} {
		for _, tc := range []struct {
			method, path string
			want         int
		}{{"GET", "/updates", 200}, {"GET", "/updates?inspect=panel", 403}, {"GET", "/updates?inspect=" + util.New().String(), 403}, {"POST", "/updates", 403}, {"POST", "/updates?check=1", 403}} {
			r := httptest.NewRequest(tc.method, tc.path, nil)
			w := httptest.NewRecorder()
			a.releaseUpdates(w, r.WithContext(admin.WithPrincipal(r.Context(), admin.Principal{Role: role, Permissions: admin.PermissionsForRole(role)})))
			if w.Code != tc.want {
				t.Fatal(role, tc, w.Code)
			}
			if tc.want == 200 {
				var got map[string]any
				if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
					t.Fatal(err)
				}
				want := map[string]any{"catalog": map[string]any{"checked_ms": float64(12), "check_failed": true, "panel": map[string]any{"current": "0.1.5", "available": "0.1.7"}}}
				if !reflect.DeepEqual(got, want) {
					t.Fatal(role, got)
				}
			}
		}
	}
}
