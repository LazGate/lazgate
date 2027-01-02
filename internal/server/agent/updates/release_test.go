package updates

import (
	"encoding/json"
	"laz/internal/common/digest"
	"laz/internal/common/util"
	"strings"
	"testing"
)

func fixture() (Release, Inventory) {
	a := Artifact{"binary", digest.Sum256([]byte("artifact"))}
	r := Release{Schema: 1, Version: "v1.10.0", AgentCompatibility: Range{"1.0.0", "1.10.0"}, ServerCompatibility: Range{"1.0.0", "1.10.0"}, Components: map[Component]ComponentRelease{}}
	inv := Inventory{ServiceImpacts: map[string]map[string]string{}, HostID: util.New(), Architecture: "amd64", Fingerprint: digest.Sum256([]byte("host"))}
	for _, unit := range []string{"lazgate-updater.service", primaryUnit[LazGate], primaryUnit[Hysteria], primaryUnit[Amnezia], primaryUnit[Masque], primaryUnit[HysteriaCascade], primaryUnit[Cascade]} {
		inv.ServiceImpacts[unit] = map[string]string{unit: "active"}
	}
	for _, c := range []Component{Hysteria, Masque, Cascade} {
		label := string(c) + "/20261203T010000Z-pre-preserve-state.sh"
		r.Components[c] = ComponentRelease{Stops: []string{primaryUnit[c]}, Version: r.Version, Sources: Range{"1.0.0", "1.10.0"}, Binaries: map[string]Artifact{"amd64": a}, Migrations: a, Steps: []Migration{{Label: label, Phase: "pre", SHA256: digest.Sum256([]byte(label)), Function: "lazgate_migration_0"}}, Baselines: map[string][]string{"v1.0.0": {}}, Uninstaller: &Procedure{"1.1.0", a}}
		r.Order = append(r.Order, Step{Component: c, Action: "migrate", Label: label}, Step{Component: c, Action: "replace"})
		inv.Components = append(inv.Components, Installed{Component: c, Version: "1.0.0", InstallationID: util.New()})
	}
	return r, inv
}
func TestVersion(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
	}{{"1.9.0", "v1.10.0", -1}, {"v1.0.0-rc.2", "1.0.0-rc.10", -1}, {"1.0.0-rc.1", "1.0.0", -1}, {"1.0.0+foo", "v1.0.0+bar", 0}} {
		n, e := Compare(tc.a, tc.b)
		if e != nil || n != tc.want {
			t.Fatalf("%+v: %d %v", tc, n, e)
		}
	}
	for _, v := range []string{"dev", "latest", "1.2", "1.01.0", "1.0.0-01"} {
		if _, e := Version(v); e == nil {
			t.Fatalf("accepted %s", v)
		}
	}
}
func TestWholeHostPlan(t *testing.T) {
	r, inv := fixture()
	p, e := Prepare(inv, r, "1.10.0", false)
	if e != nil {
		t.Fatal(e)
	}
	if len(p.Components) != 3 || len(p.Order) != 6 {
		t.Fatalf("partial plan: %+v", p)
	}
	delete(r.Components, Masque)
	if _, e = Prepare(inv, r, "1.10.0", false); e == nil {
		t.Fatal("omitted physical component accepted")
	}
}
func TestBaselineAndMarks(t *testing.T) {
	r, inv := fixture()
	first := r.Components[Hysteria].Steps[0]
	inv.Components[0].Marks = map[string]digest.SHA256{first.Label: first.SHA256}
	p, e := Prepare(inv, r, "1.10.0", false)
	if e != nil {
		t.Fatal(e)
	}
	if len(p.Order) != 5 {
		t.Fatal("successful migration not skipped")
	}
	inv.Components[0].Marks[first.Label] = digest.Sum256([]byte("changed"))
	if _, e = Prepare(inv, r, "1.10.0", false); e == nil {
		t.Fatal("changed applied migration accepted")
	}
	inv.Components[0].Marks = nil
	c := r.Components[Hysteria]
	c.Baselines["v1.0.0"] = []string{first.Label}
	r.Components[Hysteria] = c
	p, e = Prepare(inv, r, "1.10.0", false)
	if e != nil || len(p.Components[0].Baseline) != 1 || len(p.Order) != 5 {
		t.Fatalf("baseline not preserved: %+v %v", p, e)
	}
}
func TestLegacyDualArchitectureRelease(t *testing.T) {
	r, inv := fixture()
	for _, component := range r.Components {
		component.Binaries["arm64"] = Artifact{"legacy-arm64", digest.Sum256([]byte("legacy"))}
	}
	if _, err := Prepare(inv, r, "1.10.0", false); err != nil {
		t.Fatal(err)
	}
	inv.Architecture = "arm64"
	if _, err := Prepare(inv, r, "1.10.0", false); err == nil || !strings.Contains(err.Error(), "unsupported architecture") {
		t.Fatalf("unexpected result for ARM host: %v", err)
	}
}

func TestPlanningRejectsUnsafeTransitions(t *testing.T) {
	for _, name := range []string{"blocked", "unknown", "unsupported", "arch", "downgrade", "dependency", "phase", "duplicate"} {
		t.Run(name, func(t *testing.T) {
			r, inv := fixture()
			switch name {
			case "blocked":
				inv.Blocked = "unfinished cleanup"
			case "unknown":
				inv.Components[0].Version = "dev"
			case "unsupported":
				inv.Components[0].Version = "0.9.0"
			case "arch":
				inv.Architecture = "mips"
			case "downgrade":
				inv.Components[0].Version = "2.0.0"
			case "dependency":
				c := r.Components[Hysteria]
				c.Steps[0].Requires = []string{r.Components[Masque].Steps[0].Label}
				r.Components[Hysteria] = c
			case "phase":
				r.Order[0], r.Order[1] = r.Order[1], r.Order[0]
			case "duplicate":
				inv.Components = append(inv.Components, inv.Components[0])
			}
			if _, e := Prepare(inv, r, "1.10.0", false); e == nil {
				t.Fatal("unsafe plan accepted")
			}
		})
	}
}
func TestNoAbsentComponentInstalled(t *testing.T) {
	r, inv := fixture()
	inv.Components = inv.Components[:1]
	p, e := Prepare(inv, r, "1.10.0", false)
	if e != nil {
		t.Fatal(e)
	}
	if len(p.Components) != 1 {
		t.Fatal("absent component selected")
	}
}
func TestReleaseRoundtripAndScripts(t *testing.T) {
	r, inv := fixture()
	raw, _ := json.Marshal(r)
	if _, e := DecodeRelease(raw); e != nil {
		t.Fatal(e)
	}
	p, e := Prepare(inv, r, "1.10.0", false)
	if e != nil {
		t.Fatal(e)
	}
	script, e := LaunchScript(p, OfficialBase+"/download/v1.10.0")
	if e != nil || strings.Contains(script, "systemctl enable lazgate-release") {
		t.Fatal(e)
	}
	for _, action := range []string{"retry", "resume", "execute", "restart"} {
		if _, e := ControlScript(p.ID, action); e == nil {
			t.Fatal("exposed replay action")
		}
	}
}

func TestSelfUpdateAlwaysReplacesUpdater(t *testing.T) {
	r, inv := fixture()
	c := r.Components[Hysteria]
	c.Uninstaller = nil
	c.Steps = []Migration{}
	c.Stops = []string{primaryUnit[LazGate], "lazgate-updater.service"}
	c.UpdaterBinaries = c.Binaries
	r.Components = map[Component]ComponentRelease{LazGate: c}
	r.Order = []Step{{Component: LazGate, Action: "replace-updater"}, {Component: LazGate, Action: "replace"}}
	inv.Components = []Installed{{Component: LazGate, Version: "1.0.0"}}
	p, e := Prepare(inv, r, "1.0.0", true)
	if e != nil || len(p.Order) != 2 || p.Order[0].Action != "replace-updater" {
		t.Fatalf("helper omitted: %+v %v", p, e)
	}
	r.Order = r.Order[1:]
	if r.Validate() == nil {
		t.Fatal("accepted missing helper transition")
	}
}

func TestEmbeddedHysteriaCascadeHasIndependentMigrations(t *testing.T) {
	r, inv := fixture()
	inv.Components = inv.Components[:1]
	parent := inv.Components[0]
	c := r.Components[Hysteria]
	c.ConfigurationOnly = true
	c.Stops = []string{primaryUnit[HysteriaCascade]}
	c.Binaries = nil
	c.Uninstaller = nil
	step := c.Steps[0]
	step.Label = strings.Replace(step.Label, string(Hysteria), string(HysteriaCascade), 1)
	c.Steps = []Migration{step}
	r.Components[HysteriaCascade] = c
	r.Order = append(r.Order, Step{Component: HysteriaCascade, Action: "migrate", Label: step.Label}, Step{Component: HysteriaCascade, Action: "verify"})
	inv.Components = append(inv.Components, Installed{Component: HysteriaCascade, Version: parent.Version, InstallationID: parent.InstallationID})
	p, e := Prepare(inv, r, "1.10.0", false)
	if e != nil {
		t.Fatal(e)
	}
	if len(p.Components) != 2 || len(p.Order) != 4 {
		t.Fatalf("incomplete embedded cascade plan: %+v", p)
	}
	for _, s := range p.Order {
		if s.Component == Cascade || (s.Component == HysteriaCascade && s.Action == "replace") {
			t.Fatal("utility binary requested for embedded cascade")
		}
	}
	inv.Components[1].InstallationID = util.New()
	if _, e = Prepare(inv, r, "1.10.0", false); e == nil {
		t.Fatal("accepted foreign cascade owner")
	}
}

func TestPlanShowsInspectedDependentServiceStops(t *testing.T) {
	r, inv := fixture()
	c := r.Components[Cascade]
	c.Stops = []string{"lazgate-cascade-routing.service", "lazgate-cascade-utils.service"}
	r.Components[Cascade] = c
	inv.ServiceImpacts["lazgate-cascade-routing.service"] = map[string]string{"lazgate-cascade-routing.service": "active", "laz-masque.service": "active", "awg-quick@awg0.service": "active", "idle.service": "inactive"}
	p, e := Prepare(inv, r, "1.10.0", false)
	if e != nil {
		t.Fatal(e)
	}
	var stops []string
	for _, c := range p.Components {
		if c.Installed.Component == Cascade {
			stops = c.Stops
		}
	}
	if strings.Join(stops, ",") != "awg-quick@awg0.service,laz-masque.service,lazgate-cascade-routing.service" {
		t.Fatal("incomplete planned service impact", stops)
	}
	inv.ServiceImpacts = nil
	if _, e = Prepare(inv, r, "1.10.0", false); e == nil {
		t.Fatal("uninspected stop accepted")
	}
}

func TestIncompleteOrAmbiguousDescriptorRejected(t *testing.T) {
	for name, change := range map[string]func(*ComponentRelease){
		"missing stops":      func(c *ComponentRelease) { c.Stops = nil },
		"empty stops":        func(c *ComponentRelease) { c.Stops = []string{} },
		"other service":      func(c *ComponentRelease) { c.Stops = []string{"other.service"} },
		"null steps":         func(c *ComponentRelease) { c.Steps = nil },
		"ambiguous baseline": func(c *ComponentRelease) { c.Baselines["1.0.0"] = []string{c.Steps[0].Label} },
		"conflicting artifact": func(c *ComponentRelease) {
			c.Artifacts = []Artifact{{Name: c.Migrations.Name, SHA256: digest.Sum256([]byte("other"))}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			r, _ := fixture()
			c := r.Components[Hysteria]
			change(&c)
			r.Components[Hysteria] = c
			raw, _ := json.Marshal(r)
			if _, err := DecodeRelease(raw); err == nil {
				t.Fatal("descriptor accepted")
			}
		})
	}
}
