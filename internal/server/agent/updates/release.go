// Package updates plans whole-host releases independently of transport delivery.
package updates

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"golang.org/x/mod/semver"
	"laz/internal/common/digest"
	"laz/internal/common/firewall"
	"laz/internal/common/util"
)

type Component string

const (
	LazGate         Component = "lazgate"
	Hysteria        Component = "hysteria-agent"
	Amnezia         Component = "amnezia-agent"
	Shoes           Component = "shoes-agent"
	Masque          Component = "masque-agent"
	Cascade         Component = "cascade"
	HysteriaCascade Component = "hysteria-cascade"
)

var Components = []Component{LazGate, Hysteria, Amnezia, Masque, Shoes, Cascade, HysteriaCascade}

func (c Component) Valid() bool {
	for _, v := range Components {
		if c == v {
			return true
		}
	}
	return false
}
func (c Component) Provenance() string {
	switch c {
	case Hysteria, HysteriaCascade:
		return "hysteria"
	case Amnezia:
		return "amnezia"
	case Shoes:
		return "shoes"
	case Masque:
		return "masque"
	case Cascade:
		return "cascade"
	}
	return ""
}
func Version(s string) (string, error) {
	if !strings.HasPrefix(s, "v") {
		s = "v" + s
	}
	// Require the full release version, unlike semver's v1/v1.2 shorthand.
	if !semver.IsValid(s) || strings.Count(strings.SplitN(strings.SplitN(s, "+", 2)[0], "-", 2)[0], ".") != 2 {
		return "", fmt.Errorf("unknown release version %q", s)
	}
	return s, nil
}
func Compare(a, b string) (int, error) {
	a, e := Version(a)
	if e != nil {
		return 0, e
	}
	b, e = Version(b)
	if e != nil {
		return 0, e
	}
	return semver.Compare(a, b), nil
}

type Range struct {
	Min string `json:"min"`
	Max string `json:"max"`
}

func (r Range) Contains(v string) bool {
	a, e := Compare(v, r.Min)
	b, f := Compare(v, r.Max)
	return e == nil && f == nil && a >= 0 && b <= 0
}

type Artifact struct {
	Name   string        `json:"name"`
	SHA256 digest.SHA256 `json:"sha256"`
}
type Migration struct {
	Label    string        `json:"label"`
	Phase    string        `json:"phase"`
	SHA256   digest.SHA256 `json:"sha256"`
	Requires []string      `json:"requires"`
	Function string        `json:"function"`
}
type Procedure struct {
	Version  string   `json:"version"`
	Artifact Artifact `json:"artifact"`
}
type ComponentRelease struct {
	ConfigurationOnly bool                `json:"configuration_only,omitempty"`
	UpdaterBinaries   map[string]Artifact `json:"updater_binaries,omitempty"`
	Artifacts         []Artifact          `json:"artifacts,omitempty"`
	Version           string              `json:"version"`
	Sources           Range               `json:"sources"`
	Binaries          map[string]Artifact `json:"binaries"`
	Migrations        Artifact            `json:"migrations"`
	Steps             []Migration         `json:"steps"`
	// Baselines map recognized source releases to the exact covered labels. An
	// absent key is unknown, not an empty fresh installation.
	Baselines   map[string][]string `json:"baselines"`
	Stops       []string            `json:"stops"`
	Uninstaller *Procedure          `json:"uninstaller,omitempty"`
}
type Step struct {
	Component Component `json:"component"`
	Label     string    `json:"label,omitempty"`
	Action    string    `json:"action"`
}
type Release struct {
	Schema              int                            `json:"schema"`
	Version             string                         `json:"version"`
	AgentCompatibility  Range                          `json:"agent_compatibility"`
	ServerCompatibility Range                          `json:"server_compatibility"`
	Components          map[Component]ComponentRelease `json:"components"`
	Order               []Step                         `json:"order"`
}

var migrationName = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}Z-(pre|post)-[a-z][a-z0-9]*(-[a-z0-9]+)*\.sh$`)
var artifactName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)
var functionName = regexp.MustCompile(`^lazgate_migration_[0-9]+$`)
var serviceName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9@_.-]*\.(service|timer)$`)

var primaryUnit = map[Component]string{
	LazGate: "lazgate.service", Hysteria: "lazgate-hysteria-agent.service", Amnezia: "lazgate-amnezia-agent.service",
	Shoes: "lazgate-shoes-agent.service", Masque: "lazgate-masque-agent.service", Cascade: "lazgate-cascade-routing.service", HysteriaCascade: "hysteria-server.service",
}

func validArtifact(a Artifact) bool {
	return artifactName.MatchString(a.Name) && a.SHA256 != (digest.SHA256{})
}
func (r Release) Validate() error {
	if r.Schema != 1 {
		return errors.New("unsupported release descriptor")
	}
	if _, e := Version(r.Version); e != nil {
		return e
	}
	for _, bounds := range []Range{r.AgentCompatibility, r.ServerCompatibility} {
		if c, e := Compare(bounds.Min, bounds.Max); e != nil || c > 0 {
			return errors.New("invalid compatibility range")
		}
	}
	known := map[string]Migration{}
	owners := map[string]Component{}
	artifacts := map[string]digest.SHA256{}
	for c, v := range r.Components {
		if !c.Valid() {
			return fmt.Errorf("unknown component %s", c)
		}
		if _, e := Version(v.Version); e != nil {
			return e
		}
		if n, e := Compare(v.Sources.Min, v.Sources.Max); e != nil || n > 0 {
			return errors.New("invalid source range")
		}
		if !validArtifact(v.Migrations) || (!v.ConfigurationOnly && len(v.Binaries) == 0) {
			return errors.New("missing component artifacts")
		}
		if c == LazGate {
			for arch := range v.Binaries {
				if !validArtifact(v.UpdaterBinaries[arch]) {
					return errors.New("missing updater binary")
				}
			}
		} else if len(v.UpdaterBinaries) > 0 {
			return errors.New("updater artifacts belong only to the panel")
		}
		if v.ConfigurationOnly != (c == HysteriaCascade) || (v.ConfigurationOnly && (len(v.Binaries) > 0 || v.Uninstaller != nil)) {
			return errors.New("invalid configuration-only component")
		}
		for _, a := range v.Artifacts {
			if !validArtifact(a) {
				return errors.New("invalid auxiliary artifact")
			}
		}
		for arch, a := range v.Binaries {
			if (arch != "amd64" && arch != "arm64") || !validArtifact(a) {
				return errors.New("invalid binary artifact")
			}
		}
		if !slices.Contains(v.Stops, primaryUnit[c]) || (c == LazGate && !slices.Contains(v.Stops, "lazgate-updater.service")) {
			return fmt.Errorf("%s: stops must include the managed services", c)
		}
		for _, s := range v.Stops {
			if !serviceName.MatchString(s) {
				return errors.New("invalid service")
			}
		}
		if c != LazGate && !v.ConfigurationOnly && v.Uninstaller == nil {
			return errors.New("missing uninstaller")
		}
		if v.Uninstaller != nil {
			if !regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`).MatchString(v.Uninstaller.Version) || !validArtifact(v.Uninstaller.Artifact) {
				return errors.New("invalid uninstaller")
			}
		}
		if v.Steps == nil {
			return fmt.Errorf("%s: steps must be an array", c)
		}
		files := append([]Artifact{v.Migrations}, v.Artifacts...)
		for _, a := range v.Binaries {
			files = append(files, a)
		}
		for _, a := range v.UpdaterBinaries {
			files = append(files, a)
		}
		if v.Uninstaller != nil {
			files = append(files, v.Uninstaller.Artifact)
		}
		for _, a := range files {
			if hash, ok := artifacts[a.Name]; ok && hash != a.SHA256 {
				return fmt.Errorf("conflicting checksums for release artifact %s", a.Name)
			}
			artifacts[a.Name] = a.SHA256
		}
		for _, m := range v.Steps {
			name, ok := strings.CutPrefix(m.Label, string(c)+"/")
			if !ok || !migrationName.MatchString(name) || !strings.Contains(name, "-"+m.Phase+"-") || (m.Phase != "pre" && m.Phase != "post") || !functionName.MatchString(m.Function) || m.SHA256 == (digest.SHA256{}) {
				return errors.New("invalid migration")
			}
			if _, err := time.Parse("20060102T150405Z", name[:16]); err != nil {
				return errors.New("invalid migration timestamp")
			}
			if _, ok := known[m.Label]; ok {
				return errors.New("duplicate migration")
			}
			known[m.Label] = m
			owners[m.Label] = c
		}
		baselineVersions := map[string]bool{}
		for version, labels := range v.Baselines {
			key, e := Version(version)
			if e != nil {
				return e
			}
			if baselineVersions[key] {
				return fmt.Errorf("duplicate baseline version %s for %s", key, c)
			}
			baselineVersions[key] = true
			seen := map[string]bool{}
			for _, l := range labels {
				if owners[l] != c || seen[l] {
					return errors.New("invalid baseline")
				}
				seen[l] = true
			}
		}
	}
	replaced := map[Component]bool{}
	updaterReplaced := false
	executed := map[string]bool{}
	for _, s := range r.Order {
		if _, ok := r.Components[s.Component]; !ok {
			return errors.New("unknown order component")
		}
		switch s.Action {
		case "replace-updater":
			if s.Component != LazGate || s.Label != "" || updaterReplaced || replaced[LazGate] {
				return errors.New("invalid updater replacement order")
			}
			updaterReplaced = true
		case "replace", "verify":
			if (s.Action == "verify") != r.Components[s.Component].ConfigurationOnly {
				return errors.New("invalid component transition")
			}
			if s.Label != "" || replaced[s.Component] {
				return errors.New("duplicate binary replacement")
			}
			replaced[s.Component] = true
		case "migrate":
			m, ok := known[s.Label]
			if !ok || owners[s.Label] != s.Component || executed[s.Label] {
				return errors.New("invalid migration order")
			}
			if (m.Phase == "post") != replaced[s.Component] {
				return errors.New("migration phase conflicts with binary replacement; intermediate release required")
			}
			for _, d := range m.Requires {
				if !executed[d] {
					return fmt.Errorf("unsatisfied migration dependency %s", d)
				}
			}
			executed[s.Label] = true
		default:
			return errors.New("unknown release action")
		}
	}
	if _, exists := r.Components[LazGate]; exists && !updaterReplaced {
		return errors.New("missing updater replacement")
	}
	if len(replaced) != len(r.Components) || len(executed) != len(known) {
		return errors.New("incomplete release order")
	}
	return nil
}
func DecodeRelease(raw []byte) (Release, error) {
	var r Release
	d := json.NewDecoder(strings.NewReader(string(raw)))
	d.DisallowUnknownFields()
	if e := d.Decode(&r); e != nil {
		return r, e
	}
	if d.Decode(new(any)) != io.EOF {
		return r, errors.New("trailing release description data")
	}
	return r, r.Validate()
}

type Installed struct {
	Release        string                   `json:"release,omitempty"`
	Component      Component                `json:"component"`
	Version        string                   `json:"version"`
	InstallationID util.UUID                `json:"installation_id"`
	Marks          map[string]digest.SHA256 `json:"marks"`
}
type Inventory struct {
	UFWMode        firewall.UFWMode             `json:"ufw_mode,omitempty"`
	VPSFingerprint digest.SHA256                `json:"vps_fingerprint,omitzero"`
	PanelRelease   string                       `json:"panel_release,omitempty"`
	HostRelease    string                       `json:"host_release,omitempty"`
	ServiceImpacts map[string]map[string]string `json:"service_impacts"`
	HostID         util.UUID                    `json:"host_id"`
	Architecture   string                       `json:"architecture"`
	Components     []Installed                  `json:"components"`
	Blocked        string                       `json:"blocked,omitempty"`
	Fingerprint    digest.SHA256                `json:"fingerprint"`
}
type PlannedComponent struct {
	Stops     []string         `json:"stops"`
	Installed Installed        `json:"installed"`
	Target    ComponentRelease `json:"target"`
	Baseline  []Migration      `json:"baseline"`
}
type Plan struct {
	NetworkPaths      []firewall.PlanEntry    `json:"network_paths,omitempty"`
	Firewall          *FirewallReview         `json:"ufw_activation,omitempty"`
	NodeInstallations map[util.UUID]util.UUID `json:"node_installations,omitempty"`
	ID                util.UUID               `json:"id"`
	Inventory         Inventory               `json:"inventory"`
	Release           Release                 `json:"release"`
	Components        []PlannedComponent      `json:"components"`
	Order             []Step                  `json:"order"`
	NodeIDs           []util.UUID             `json:"node_ids"`
}

func Prepare(inv Inventory, r Release, serverVersion string, self bool) (Plan, error) {
	p := Plan{ID: util.New(), Inventory: inv, Release: r}
	if e := r.Validate(); e != nil {
		return p, e
	}
	if inv.Architecture != "amd64" {
		return p, errors.New("unsupported architecture")
	}
	if inv.Blocked != "" {
		return p, errors.New(inv.Blocked)
	}
	if inv.HostID.IsZero() || inv.Fingerprint == (digest.SHA256{}) || len(inv.Components) == 0 {
		return p, errors.New("incomplete physical host inventory")
	}
	if !self && !r.ServerCompatibility.Contains(serverVersion) {
		return p, errors.New("Panel version is incompatible; update the panel or use an intermediate release")
	}
	selected := map[Component]map[string]bool{}
	for _, installed := range inv.Components {
		c := installed.Component
		if (c == LazGate) != self {
			if self {
				continue
			}
			if c == LazGate {
				continue
			}
		}
		if _, ok := selected[c]; ok {
			return p, errors.New("ambiguous installed component")
		}
		target, ok := r.Components[c]
		if !ok {
			return p, fmt.Errorf("release omits installed component %s", c)
		}
		if !target.Sources.Contains(installed.Version) {
			return p, fmt.Errorf("%s: unsupported source %s; intermediate release required", c, installed.Version)
		}
		if n, e := Compare(installed.Version, target.Version); e != nil || n > 0 {
			return p, errors.New("downgrades are not supported")
		}
		if _, ok := target.Binaries[inv.Architecture]; !ok && !target.ConfigurationOnly {
			return p, errors.New("unsupported architecture")
		}
		pc := PlannedComponent{Installed: installed, Target: target}
		candidates := append([]string{}, target.Stops...)
		if c == Cascade {
			candidates = append(candidates, "lazgate-cascade-utils.timer")
		}
		affected := map[string]bool{}
		for _, unit := range candidates {
			states, exists := inv.ServiceImpacts[unit]
			if !exists {
				if c == Cascade && (unit == "lazgate-cascade-utils.timer" || unit == "lazgate-cascade-utils.service") {
					continue
				}
				return p, fmt.Errorf("service impact was not inspected: %s", unit)
			}
			for dependent, state := range states {
				if !serviceName.MatchString(dependent) || (state != "active" && state != "inactive" && state != "failed") {
					return p, errors.New("invalid inspected service state")
				}
				if dependent == unit || state == "active" {
					affected[dependent] = true
				}
			}
			if _, exists := states[unit]; !exists {
				return p, errors.New("missing inspected primary service state")
			}
		}
		pc.Stops = []string{}
		for unit := range affected {
			pc.Stops = append(pc.Stops, unit)
		}
		sort.Strings(pc.Stops)

		covered := map[string]bool{}
		var labels []string
		found := false
		sourceVersion, _ := Version(installed.Version)
		for v, baseline := range target.Baselines {
			normalized, _ := Version(v)
			if normalized == sourceVersion {
				labels = baseline
				found = true
				break
			}
		}
		if !found {
			return p, fmt.Errorf("%s: no trustworthy baseline for %s", c, installed.Version)
		}
		for _, label := range labels {
			covered[label] = true
		}

		pending := map[string]bool{}
		for _, m := range target.Steps {
			if hash, ok := installed.Marks[m.Label]; ok {
				if hash != m.SHA256 {
					return p, fmt.Errorf("migration checksum changed: %s", m.Label)
				}
			} else if covered[m.Label] {
				pc.Baseline = append(pc.Baseline, m)
			} else {
				pending[m.Label] = true
			}
		}
		if c == Masque && (pending["masque-agent/20261206T231052Z-post-upgrade-transport-server.sh"] || pending["masque-agent/20261203T180001Z-post-reload-authorization-port.sh"]) && !slices.Contains(pc.Stops, "laz-masque.service") {
			pc.Stops = append(pc.Stops, "laz-masque.service")
			sort.Strings(pc.Stops)
		}
		selected[c] = pending
		p.Components = append(p.Components, pc)
	}
	for _, component := range p.Components {
		if component.Installed.Component == HysteriaCascade {
			found := false
			for _, parent := range p.Components {
				if parent.Installed.Component == Hysteria && parent.Installed.InstallationID == component.Installed.InstallationID && parent.Installed.Version == component.Installed.Version && parent.Target.Version == component.Target.Version {
					found = true
				}
			}
			if !found {
				return p, errors.New("Hysteria cascade requires its matching agent")
			}
		}
	}
	if len(p.Components) == 0 {
		return p, errors.New("no installed components selected")
	}
	for _, s := range r.Order {
		pending, ok := selected[s.Component]
		if !ok {
			continue
		}
		if s.Action == "replace" || s.Action == "replace-updater" || s.Action == "verify" || pending[s.Label] {
			if s.Action == "migrate" {
				for _, m := range r.Components[s.Component].Steps {
					if m.Label == s.Label {
						for _, d := range m.Requires {
							owner := Component(strings.SplitN(d, "/", 2)[0])
							if _, ok := selected[owner]; !ok {
								return p, fmt.Errorf("required component %s is absent", owner)
							}
						}
					}
				}
			}
			p.Order = append(p.Order, s)
		}
	}
	return p, nil
}
