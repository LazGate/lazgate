package updates

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestInstalledReleaseUsesInstallationEvidence(t *testing.T) {
	r, inv := fixture()
	for _, tc := range []struct {
		name   string
		change func(*Inventory)
		want   string
	}{
		{"baseline without release descriptor", func(*Inventory) {}, ""},
		{"matching release descriptor", func(i *Inventory) {
			for k := range i.Components {
				i.Components[k].Version = r.Version
			}
		}, r.Version},
		{"different agents", func(i *Inventory) { i.Components[0].Version = "1.2.0" }, ""},
		{"unrecognized binary", func(i *Inventory) { i.Components = i.Components[:1]; i.Components[0].Version = "2.3.4" }, ""},
		{"confirmed whole host", func(i *Inventory) { i.HostRelease = "2.1.0" }, "v2.1.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			copy := inv
			copy.Components = append([]Installed{}, inv.Components...)
			tc.change(&copy)
			v, err := installedRelease(copy, false, []Release{r})
			if v != tc.want || (err != nil) != (tc.want == "") {
				t.Fatal(v, err)
			}
		})
	}
}

type catalogFixture struct {
	mu       sync.Mutex
	cat      Catalog
	requests atomic.Int64
	checks   atomic.Int64
}

func (f *catalogFixture) RoundTrip(*http.Request) (*http.Response, error) {
	f.requests.Add(1)
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("[]"))}, nil
}
func (f *catalogFixture) LoadCatalog(context.Context, string) (Catalog, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cat, nil
}
func (f *catalogFixture) SaveCatalog(_ context.Context, _ string, c Catalog) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cat = c
	f.checks.Add(1)
	return nil
}
func (f *catalogFixture) SaveCatalogError(_ context.Context, _ string, reason string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cat.Error = reason
	f.checks.Add(1)
	return nil
}
func (f *catalogFixture) NotifyRelease(context.Context, string) error {
	return errors.New("unexpected notification")
}

func TestCatalogScheduleAndPageReads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		cache := &catalogFixture{}
		svc := Service{Catalog: cache, Source: Source{Base: "https://mirror.test", Client: &http.Client{Transport: cache}}}
		go svc.RunCatalog(ctx)
		synctest.Wait()
		for range 2 {
			cat, err := svc.SavedCatalog(ctx)
			if err != nil || cat.CheckedMS == 0 {
				t.Fatal(cat, err)
			}
		}
		if err := svc.CheckNow(ctx); err != nil {
			t.Fatal(err)
		}
		time.Sleep(24*time.Hour - time.Second)
		synctest.Wait()
		if cache.requests.Load() != 2 || cache.checks.Load() != 2 {
			t.Fatal(cache)
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if cache.requests.Load() != 3 || cache.checks.Load() != 3 {
			t.Fatal(cache)
		}
	})
}

type tableStore struct {
	readinessStore
	nodes   []model.Node
	listErr error
}

func (s tableStore) ListNodesChecked() ([]model.Node, error) { return s.nodes, s.listErr }

func TestProjectedPanelOptionsAndImmediateAdmission(t *testing.T) {
	release, inv := fixture()
	node := util.New()
	inv.Components = inv.Components[:1]
	inv.HostRelease = "v1.0.0"
	raw, err := json.Marshal(inv)
	if err != nil {
		t.Fatal(err)
	}
	store := tableStore{readinessStore: readinessStore{installation: inv.Components[0].InstallationID}, nodes: []model.Node{{ID: node, Status: model.StatusActive}}}
	lower := release
	lower.Version = "v1.8.0"
	lower.ServerCompatibility = Range{"1.0.0", "1.10.0"}
	release.ServerCompatibility = Range{"1.9.0", "1.10.0"}
	cat := Catalog{Releases: []Release{release, lower}}
	svc := Service{runningRelease: "1.8.0", Catalog: &catalogFixture{cat: cat}, Store: store, ServerVersion: "1.8.0", RunRemote: func(context.Context, util.UUID, string) (string, error) { return string(raw), nil }}
	row := svc.Inspect(t.Context(), node, cat)
	if row.Error != "" || len(row.Options) != 2 || row.Options[0].Immediate || !row.Options[1].Immediate || len(row.Options[0].Panels) != 1 || row.Options[0].Panels[0] != release.Version {
		t.Fatalf("%+v", row)
	}
	if _, err = svc.Prepare(t.Context(), node, release.Version); err == nil {
		t.Fatal("dependent single launch accepted")
	}
	if _, err = svc.PrepareFor(t.Context(), node, release.Version, release.Version); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.PrepareFor(t.Context(), node, release.Version, lower.Version); err == nil {
		t.Fatal("panel ceiling ignored")
	}
}

type catalogMirror map[string][]byte

func (m catalogMirror) RoundTrip(req *http.Request) (*http.Response, error) {
	body, ok := m[req.URL.Path]
	if !ok {
		return nil, errors.New("missing mirror fixture")
	}
	if body == nil {
		return &http.Response{StatusCode: 503, Body: http.NoBody}, nil
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(body))}, nil
}

type notices struct {
	catalogFixture
	versions      []string
	deliveryFails atomic.Bool
}

func (n *notices) NotifyRelease(_ context.Context, v string) error {
	if n.deliveryFails.Load() {
		return errors.New("cannot list recipients")
	}
	n.versions = append(n.versions, v)
	return nil
}

type installationLookupStore struct {
	tableStore
	lookupErr error
}

func (s installationLookupStore) GetActiveAgentInstallation(util.UUID) (model.AgentInstallation, error) {
	return model.AgentInstallation{}, s.lookupErr
}

func newCatalogService() (*Service, *notices, catalogMirror) {
	r, inv := fixture()
	c := r.Components[Hysteria]
	c.Uninstaller = nil
	c.Steps = []Migration{}
	c.Stops = []string{primaryUnit[LazGate], "lazgate-updater.service"}
	c.UpdaterBinaries = c.Binaries
	inv.Components = []Installed{{Component: LazGate, Version: "1.0.0"}}
	raw, _ := json.Marshal(inv)
	mirror := catalogMirror{"/index.json": []byte(`["v1.1.0","v0.9.0","v1.3.0","v1.2.0"]`), "/download/v0.9.0/release-v2.json": []byte("{")}
	for _, v := range []string{"v1.1.0", "v1.2.0", "v1.3.0"} {
		r.Version = v
		c.Version = v
		c.Sources = Range{"1.0.0", v}
		if v == "v1.3.0" {
			c.Sources.Min = "1.2.0"
		}
		r.Components = map[Component]ComponentRelease{LazGate: c}
		r.Order = []Step{{Component: LazGate, Action: "replace-updater"}, {Component: LazGate, Action: "replace"}}
		mirror["/download/"+v+"/release-v2.json"], _ = json.Marshal(r)
	}
	cache := &notices{}
	svc := &Service{Store: tableStore{}, Catalog: cache, ServerVersion: "1.0.0", Source: Source{Base: "https://mirror.test", Client: &http.Client{Transport: mirror}}, RunRemote: func(context.Context, util.UUID, string) (string, error) { return string(raw), nil }}
	return svc, cache, mirror
}
func TestRefreshSelectsOnlyNewestReachablePanelRelease(t *testing.T) {
	svc, cache, mirror := newCatalogService()
	if v, err := svc.refresh(t.Context()); err != nil || v != "1.2.0" {
		t.Fatal(v, err)
	}
	if !strings.Contains(cache.cat.Error, "v0.9.0") || len(cache.cat.Releases) != 3 {
		t.Fatal(cache.cat)
	}

	node := model.Node{ID: util.New(), Name: "Berlin", Status: model.StatusActive}
	lookup := installationLookupStore{tableStore: tableStore{nodes: []model.Node{node}}, lookupErr: errors.New("installation read failed")}
	svc.Store = lookup
	inspected := svc.Inspect(t.Context(), util.UUID{}, cache.cat)
	if len(inspected.Options) != 0 || !strings.Contains(inspected.Error, node.Name) {
		t.Fatalf("incomplete panel inspection: %+v", inspected)
	}
	if _, err := svc.Prepare(t.Context(), util.UUID{}, "1.2.0"); !errors.Is(err, lookup.lookupErr) {
		t.Fatal(err)
	}
	if v, err := svc.refresh(t.Context()); err == nil || v != "" {
		t.Fatalf("incomplete check selected release %q: %v", v, err)
	}
	lookup.lookupErr = fmt.Errorf("active installation: %w", storageerrors.ErrNotFound)
	svc.Store = lookup
	if _, err := svc.Prepare(t.Context(), util.UUID{}, "1.2.0"); err != nil {
		t.Fatal(err)
	}
	svc.Store = tableStore{listErr: errors.New("incomplete server list")}
	if v, err := svc.refresh(t.Context()); err == nil || v != "" {
		t.Fatal("incomplete server list accepted", err)
	}
	svc.Store = lookup
	mirror["/index.json"] = []byte(`["v1.3.0"]`)
	if v, err := svc.refresh(t.Context()); err != nil || v != "" {
		t.Fatal(v, err)
	}
}

func TestPanelCompletionAndDeliveryRetryUseSavedCatalog(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		svc, cache, mirror := newCatalogService()
		svc.ReleaseCompleted = make(chan struct{}, 1)
		inventory := svc.RunRemote
		svc.RunRemote = func(context.Context, util.UUID, string) (string, error) {
			return "", errors.New("update awaiting confirmation")
		}
		go svc.RunCatalog(ctx)
		synctest.Wait()
		checked := cache.cat.CheckedMS
		if !cache.cat.Panel.InspectionFailed || checked == 0 {
			t.Fatal(cache.cat)
		}
		// Both recovery paths must still work with the source offline.
		clear(mirror)
		svc.RunRemote = inventory
		cache.deliveryFails.Store(true)
		svc.ReleaseCompleted <- struct{}{}
		synctest.Wait()
		if cache.cat.Panel.InspectionFailed || cache.cat.Panel.Available != "v1.2.0" || cache.cat.CheckedMS != checked || len(cache.versions) != 0 {
			t.Fatal(cache)
		}
		cache.deliveryFails.Store(false)
		time.Sleep(time.Minute)
		synctest.Wait()
		if len(cache.versions) != 1 || cache.versions[0] != "1.2.0" || cache.checks.Load() != 2 {
			t.Fatal(cache)
		}
	})
}

func TestPartialRefreshKeepsListedTemporarilyUnavailableRelease(t *testing.T) {
	svc, cache, mirror := newCatalogService()
	ctx := t.Context()
	if _, err := svc.refresh(ctx); err != nil {
		t.Fatal(err)
	}
	const path = "/download/v1.2.0/release-v2.json"
	good := mirror[path]
	mirror[path] = nil // 503 for the intermediate release.
	mirror["/index.json"] = []byte(`["1.2.0","v1.1.0"]`)
	if v, err := svc.refresh(ctx); err != nil || v != "1.2.0" {
		t.Fatal(v, err)
	}
	if len(cache.cat.Releases) != 2 || cache.cat.Releases[0].Version != "v1.2.0" || !strings.Contains(cache.cat.Error, "503") {
		t.Fatal(cache.cat)
	}
	if _, err := svc.Prepare(ctx, util.UUID{}, "1.2.0"); err != nil {
		t.Fatal(err)
	}
	mirror[path] = []byte("{")
	if v, err := svc.refresh(ctx); err != nil || v != "1.1.0" || len(cache.cat.Releases) != 1 {
		t.Fatal(v, err, cache.cat)
	}
	mirror[path] = good
	if v, err := svc.refresh(ctx); err != nil || v != "1.2.0" || cache.cat.Error != "" {
		t.Fatal(v, err, cache.cat)
	}
}

func TestSourceFailureDoesNotScheduleCachedNotification(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		svc, cache, mirror := newCatalogService()
		cache.cat = Catalog{CheckedMS: 1, Panel: PanelSummary{Available: "v1.2.0"}}
		mirror["/index.json"] = nil
		go svc.RunCatalog(ctx)
		synctest.Wait()
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		if cache.cat.Panel.Available != "v1.2.0" || cache.cat.Error == "" || len(cache.versions) != 0 {
			t.Fatal(cache)
		}
	})
}

func TestSuccessfulIndexWithdrawsUnlistedReleaseEvenIfEveryDescriptorFails(t *testing.T) {
	for _, previouslyListed := range []bool{true, false} {
		svc, cache, mirror := newCatalogService()
		ctx := t.Context()
		if !previouslyListed {
			mirror["/index.json"] = []byte(`["1.2.0"]`)
		}
		if _, err := svc.refresh(ctx); err != nil {
			t.Fatal(err)
		}
		checked := cache.cat.CheckedMS
		mirror["/index.json"] = []byte(`["1.1.0"]`)
		mirror["/download/v1.1.0/release-v2.json"] = nil
		if _, err := svc.refresh(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Prepare(ctx, util.UUID{}, "1.2.0"); err == nil {
			t.Fatal("withdrawn release accepted")
		}
		if _, err := svc.Prepare(ctx, util.UUID{}, "1.1.0"); (err == nil) != previouslyListed {
			t.Fatal("unexpected fallback", err)
		}
		if cache.cat.CheckedMS != checked || !strings.Contains(cache.cat.Error, "503") {
			t.Fatal(cache.cat)
		}
	}
}

type dailyMirror struct {
	catalogMirror
	daily  time.Time
	status int
}

func (m dailyMirror) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Path == "/index.json" && !time.Now().Before(m.daily) {
		return &http.Response{StatusCode: m.status, Body: io.NopCloser(strings.NewReader("[]"))}, nil
	}
	return m.catalogMirror.RoundTrip(req)
}

func TestPendingDeliveryAcrossDailyCheck(t *testing.T) {
	for _, status := range []int{503, 200} {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			svc, cache, mirror := newCatalogService()
			svc.ReleaseCompleted = make(chan struct{}, 1)
			svc.Source.Client.Transport = dailyMirror{mirror, time.Now().Add(24 * time.Hour), status}
			go svc.RunCatalog(ctx)
			synctest.Wait()
			time.Sleep(24*time.Hour - 30*time.Second)
			cache.deliveryFails.Store(true)
			svc.ReleaseCompleted <- struct{}{}
			synctest.Wait()
			time.Sleep(30 * time.Second)
			synctest.Wait()
			cache.deliveryFails.Store(false)
			time.Sleep(30 * time.Second)
			synctest.Wait()
			want := 1
			if status == 503 {
				want = 2
			}
			if len(cache.versions) != want || cache.versions[want-1] != "1.2.0" {
				t.Fatal(status, cache.versions)
			}
		})
	}
}

func TestOversizedSelfUpdateIsExcludedFromPlansOptionsAndNotifications(t *testing.T) {
	svc, cache, _ := newCatalogService()
	ctx := t.Context()
	if _, err := svc.refresh(ctx); err != nil {
		t.Fatal(err)
	}
	r := &cache.cat.Releases[1]
	c := r.Components[LazGate]
	c.Migrations.Name = strings.Repeat("x", MaxLocalRequestBytes/2)
	r.Components[LazGate] = c
	descriptor, err := json.Marshal(r)
	if err != nil || len(descriptor) >= MaxLocalRequestBytes {
		t.Fatal(len(descriptor), err)
	}
	if _, err = svc.Prepare(ctx, util.UUID{}, r.Version); err == nil || !strings.Contains(err.Error(), "2 MiB") {
		t.Fatal(err)
	}
	row := svc.Inspect(ctx, util.UUID{}, cache.cat)
	if row.Error != "" || len(row.Options) != 1 || row.Options[0].Version != "v1.1.0" {
		t.Fatal(row)
	}
	version, err := svc.savePanelSummary(ctx, cache.cat)
	if err != nil || version != "1.1.0" || cache.cat.Panel.Available != "v1.1.0" {
		t.Fatal(version, cache.cat.Panel, err)
	}
	onlyOversized := Catalog{Releases: []Release{*r}}
	version, err = svc.savePanelSummary(ctx, onlyOversized)
	if err != nil || version != "" || cache.cat.Panel.Available != "" {
		t.Fatal(version, cache.cat.Panel, err)
	}

}

func TestCatalogRetriesInspectionWithoutRepeatingAnUnconfirmedNotice(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		svc, cache, _ := newCatalogService()
		svc.ReleaseCompleted = make(chan struct{}, 1)
		original := svc.RunRemote
		var offline atomic.Bool
		offline.Store(true)
		svc.RunRemote = func(ctx context.Context, node util.UUID, script string) (string, error) {
			if offline.Load() {
				return "", errors.New("updater unavailable")
			}
			return original(ctx, node, script)
		}
		go svc.RunCatalog(ctx)
		synctest.Wait()
		if !cache.cat.Panel.InspectionFailed {
			t.Fatal(cache.cat.Panel)
		}
		offline.Store(false)
		cache.deliveryFails.Store(true)
		time.Sleep(time.Minute)
		synctest.Wait()
		if cache.cat.Panel.Available == "" {
			t.Fatal("panel not inspected after recovery")
		}
		offline.Store(true)
		svc.ReleaseCompleted <- struct{}{}
		synctest.Wait()
		cache.deliveryFails.Store(false)
		time.Sleep(time.Minute)
		synctest.Wait()
		if len(cache.versions) != 0 {
			t.Fatal("stale notice", cache.versions)
		}
		offline.Store(false)
		time.Sleep(time.Minute)
		synctest.Wait()
		if len(cache.versions) != 1 {
			t.Fatal("missing verified notice", cache.versions)
		}
	})
}

func TestNullMirrorIndexPreservesCatalog(t *testing.T) {
	svc, cache, mirror := newCatalogService()
	if _, err := svc.refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	mirror["/index.json"] = []byte("null")
	if _, err := svc.refresh(t.Context()); err == nil || len(cache.cat.Releases) != 3 {
		t.Fatal(err, cache.cat)
	}
	mirror["/index.json"] = []byte("[]")
	if _, err := svc.refresh(t.Context()); err != nil || len(cache.cat.Releases) != 0 {
		t.Fatal(err, cache.cat)
	}
}
