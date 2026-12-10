package updates

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"time"

	"laz/internal/common/diagnostics"
	"laz/internal/common/util"
)

// PanelSummary contains only release numbers from the last planner check.
type PanelSummary struct {
	Current          string `json:"current,omitempty"`
	Available        string `json:"available,omitempty"`
	InspectionFailed bool   `json:"inspection_failed,omitempty"`
}
type Catalog struct {
	Panel     PanelSummary `json:"panel"`
	Releases  []Release    `json:"-"`
	CheckedMS int64        `json:"checked_ms"`
	Error     string       `json:"error,omitempty"`
}
type CatalogStore interface {
	LoadCatalog(context.Context, string) (Catalog, error)
	SaveCatalog(context.Context, string, Catalog) error
	SaveCatalogError(context.Context, string, string) error
	NotifyRelease(context.Context, string) error
}
type Option struct {
	Version        string   `json:"version"`
	Panels         []string `json:"panels,omitempty"`
	InstalledPanel bool     `json:"installed_panel"`
	Immediate      bool     `json:"immediate"`
}
type Inspection struct {
	Host    util.UUID `json:"host_id"`
	Current string    `json:"current"`
	Error   string    `json:"error,omitempty"`
	Options []Option  `json:"options"`
}

func supportsPanel(r Release, panel string) bool {
	n, e := Compare(r.Version, panel)
	return e == nil && n <= 0 && r.ServerCompatibility.Contains(panel)
}

// Fresh installation manifests and successful updates identify a release even
// when component versions differ. For legacy installations, accept a common
// build tag only if the release catalog recognizes it for every component.
func installedRelease(inv Inventory, self bool, releases []Release) (string, error) {
	receipt := inv.HostRelease
	if self {
		receipt = inv.PanelRelease
	}
	if receipt != "" {
		return Version(receipt)
	}
	var evidence []string
	complete := true
	for _, component := range inv.Components {
		if (component.Component == LazGate) != self {
			continue
		}
		if component.Release == "" {
			complete = false
			continue
		}
		v, err := Version(component.Release)
		if err != nil {
			return "", err
		}
		if !slices.Contains(evidence, v) {
			evidence = append(evidence, v)
		}
	}
	if len(evidence) > 0 {
		if !complete {
			return "", errors.New("incomplete installed release evidence")
		}
		sort.Slice(evidence, func(i, j int) bool { n, _ := Compare(evidence[i], evidence[j]); return n < 0 })
		return strings.Join(evidence, ", "), nil
	}
	var tag string
	var components []Component
	for _, c := range inv.Components {
		if (c.Component == LazGate) != self {
			continue
		}
		v, err := Version(c.Version)
		if err != nil {
			return "", err
		}
		if tag != "" && tag != v {
			return "", errors.New("installed components report different build tags and have no common release record")
		}
		tag = v
		components = append(components, c.Component)
	}
	if tag == "" {
		return "", errors.New("installation has no managed components")
	}
	recognized := self // The panel executable carries the release tag supplied by the release build.
	for _, r := range releases {
		matches := true
		for _, c := range components {
			target := r.Components[c]
			v, _ := Version(target.Version)
			matches = matches && v == tag
		}
		releaseTag, _ := Version(r.Version)
		if matches != (releaseTag == tag) {
			return "", errors.New("component versions do not uniquely identify the installed release")
		}
		recognized = recognized || matches
	}
	if !recognized {
		return "", errors.New("cannot determine the installed release: no installation record or matching release descriptor")
	}
	return tag, nil
}

func (s *Service) Inspect(ctx context.Context, node util.UUID, cat Catalog) Inspection {
	inv, err := s.Inventory(ctx, node)
	out := Inspection{Host: inv.HostID}
	if err == nil {
		out.Current, err = installedRelease(inv, node.IsZero(), cat.Releases)
	}
	if err == nil && inv.Blocked != "" {
		err = errors.New(inv.Blocked)
	}
	var host inspectedHost
	if err == nil {
		host, err = s.inspectHost(inv, node)
	}
	actual := out.Current
	if err == nil && !node.IsZero() {
		actual, err = s.installedPanel(ctx, cat)
	}
	if err != nil {
		out.Error = diagnostics.Text(err.Error())
		return out
	}
	for _, r := range cat.Releases {
		panel := actual
		if !node.IsZero() {
			panel = r.ServerCompatibility.Max
		}
		if _, err := host.plan(out.Current, r, panel); err != nil {
			continue
		}
		opt := Option{Version: r.Version, Immediate: node.IsZero() || r.ServerCompatibility.Contains(actual), InstalledPanel: supportsPanel(r, actual)}
		if !node.IsZero() {
			for _, p := range cat.Releases {
				if supportsPanel(r, p.Version) {
					opt.Panels = append(opt.Panels, p.Version)
				}
			}
		}
		out.Options = append(out.Options, opt)
	}
	return out
}

func (s *Service) fetchReleases(ctx context.Context) (Catalog, error) {
	tags, err := s.Source.Available(ctx)
	if err != nil {
		return Catalog{}, err
	}
	cat := Catalog{}
	seen := map[string]bool{}
	unavailable := map[string]bool{}
	var failures []error
	for _, tag := range tags {
		v, err := Version(tag)
		if err == nil {
			if seen[v] {
				continue
			}
			seen[v] = true
			var release Release
			release, err = s.Source.Release(ctx, v)
			if err == nil {
				cat.Releases = append(cat.Releases, release)
			}
		}
		if ctx.Err() != nil {
			return Catalog{}, ctx.Err()
		}
		if errors.Is(err, errTemporarySource) {
			unavailable[v] = true
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("release %q: %w", tag, err))
		}
	}
	if warning := errors.Join(failures...); warning != nil {
		cat.Error = diagnostics.Text(warning.Error())
	}
	if len(cat.Releases) > 0 || cat.Error == "" {
		cat.CheckedMS = time.Now().UnixMilli()
	}
	if len(unavailable) > 0 || cat.CheckedMS == 0 {
		previous, err := s.SavedCatalog(ctx)
		if err != nil {
			// The index is authoritative even when the previous snapshot cannot be read.
			cat.Error = diagnostics.Text(cat.Error + "\nCould not reuse cached release descriptions: " + err.Error())
		} else {
			if cat.CheckedMS == 0 {
				cat.CheckedMS = previous.CheckedMS
			}
			for _, release := range previous.Releases {
				version, e := Version(release.Version)
				if e == nil && unavailable[version] {
					cat.Releases = append(cat.Releases, release)
				}
			}
		}
	}
	sort.Slice(cat.Releases, func(i, j int) bool { n, _ := Compare(cat.Releases[i].Version, cat.Releases[j].Version); return n > 0 })
	return cat, nil
}

var errCatalogSave = errors.New("release catalog save failed")
var errPanelSummary = errors.New("panel summary needs reinspection")

func (s *Service) savePanelSummary(ctx context.Context, cat Catalog) (string, error) {
	cat.Panel = PanelSummary{}
	var inspectionErr error
	if len(cat.Releases) > 0 {
		inspected := s.Inspect(ctx, util.UUID{}, cat)
		cat.Panel.Current = inspected.Current
		if inspected.Error != "" {
			cat.Panel.InspectionFailed = true
			inspectionErr = fmt.Errorf("panel inspection: %s", inspected.Error)
		} else if len(inspected.Options) > 0 {
			cat.Panel.Available = inspected.Options[0].Version
		}
	} else {
		cat.Panel.Current = s.ServerVersion
		cat.Panel.InspectionFailed = cat.Error != ""
	}
	if err := s.Catalog.SaveCatalog(ctx, s.Source.base(), cat); err != nil {
		return "", errors.Join(errCatalogSave, err, inspectionErr)
	}
	if inspectionErr != nil {
		return "", errors.Join(errPanelSummary, inspectionErr)
	}
	return strings.TrimPrefix(cat.Panel.Available, "v"), nil
}

func (s *Service) refresh(ctx context.Context) (string, error) {
	cat, err := s.fetchReleases(ctx)
	if err != nil {
		return "", errors.Join(err, s.Catalog.SaveCatalogError(ctx, s.Source.base(), diagnostics.Text(err.Error())))
	}
	return s.savePanelSummary(ctx, cat)
}

func (s *Service) catalogCheckRequests() chan chan error {
	s.catalogChecksOnce.Do(func() { s.catalogChecks = make(chan chan error) })
	return s.catalogChecks
}

// CheckNow uses the catalog worker so scheduled and manual checks share retry and notification state.
func (s *Service) CheckNow(ctx context.Context) error {
	result := make(chan error, 1)
	select {
	case s.catalogCheckRequests() <- result:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case err := <-result:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Service) RunCatalog(ctx context.Context) {
	daily := time.NewTicker(24 * time.Hour)
	defer daily.Stop()
	var notifyRetry, summaryRetry, sourceRetry <-chan time.Time
	var pendingVersion string
	deliver := func(version string) {
		pendingVersion = version
		notifyRetry = nil
		if version != "" {
			if err := s.Catalog.NotifyRelease(ctx, version); err != nil && ctx.Err() == nil {
				slog.Warn("release notification failed", "version", version, "error", err)
				notifyRetry = time.After(time.Minute)
			}
		}
	}
	check := func() error {
		sourceRetry = nil
		version, err := s.refresh(ctx)
		if err != nil {
			if errors.Is(err, errCatalogSave) {
				notifyRetry, summaryRetry = nil, nil
				sourceRetry = time.After(time.Minute)
			} else if errors.Is(err, errPanelSummary) {
				notifyRetry = nil
				pendingVersion = ""
				summaryRetry = time.After(time.Minute)
			}
			slog.Warn("release check failed", "error", err)
			return err
		}
		summaryRetry = nil
		deliver(version)
		return nil
	}
	rebuild := func() {
		notifyRetry = nil
		pendingVersion = ""
		summaryRetry = nil
		cat, err := s.SavedCatalog(ctx)
		var version string
		if err == nil && cat.CheckedMS != 0 {
			version, err = s.savePanelSummary(ctx, cat)
		}
		if err != nil {
			slog.Warn("panel summary refresh failed", "error", err)
			summaryRetry = time.After(time.Minute)
			return
		}
		deliver(version)
	}
	check()
	for {
		select {
		case <-ctx.Done():
			return
		case result := <-s.catalogCheckRequests():
			result <- check()
		case <-daily.C:
			check()
		case <-sourceRetry:
			check()
		case <-notifyRetry:
			deliver(pendingVersion)
		case <-s.ReleaseCompleted:
			rebuild()
		case <-summaryRetry:
			rebuild()
		}
	}
}

func (s *Service) SavedCatalog(ctx context.Context) (Catalog, error) {
	if s.Catalog == nil {
		return Catalog{}, errors.New("release catalog unavailable")
	}
	return s.Catalog.LoadCatalog(ctx, s.Source.base())
}
