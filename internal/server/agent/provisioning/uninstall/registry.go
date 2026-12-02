// Package uninstall defines the durable host component contract. It never
// removes node registrations or derives consumers from control-plane records.
package uninstall

import (
	"errors"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const Directory = "/var/lib/lazgate"
const RegistryPath = Directory + "/components.json"
const HostLock = "/run/lazgate-host.lock"

type Component string

const (
	Hysteria      Component = "hysteria"
	Amnezia       Component = "amnezia"
	Masque        Component = "masque"
	Cascade       Component = "cascade"
	Caddy         Component = "caddy"
	AmneziaModule Component = "amnezia-module"
	AmneziaTools  Component = "amnezia-tools"
)

func (c Component) Valid() bool {
	switch c {
	case Hysteria, Amnezia, Masque, Cascade, Caddy, AmneziaTools, AmneziaModule:
		return true
	}
	return false
}

type Version string

var versionPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

func (v Version) parts() ([3]uint64, error) {
	var out [3]uint64
	if !versionPattern.MatchString(string(v)) {
		return out, errors.New("invalid uninstaller version")
	}
	for n, p := range strings.Split(string(v), ".") {
		x, err := strconv.ParseUint(p, 10, 64)
		if err != nil {
			return out, err
		}
		out[n] = x
	}
	return out, nil
}
func (v Version) Path(c Component) (string, error) {
	if !c.Valid() {
		return "", errors.New("invalid component")
	}
	if _, err := v.parts(); err != nil {
		return "", err
	}
	return Directory + "/uninstallers/" + string(c) + "/" + string(v) + ".sh", nil
}

// VersionsNewestFirst validates all input before returning an executable plan.
func VersionsNewestFirst(versions []Version) ([]Version, error) {
	out := append([]Version(nil), versions...)
	seen := map[Version]bool{}
	for _, v := range out {
		if _, err := v.parts(); err != nil {
			return nil, err
		}
		if seen[v] {
			return nil, errors.New("duplicate uninstaller version")
		}
		seen[v] = true
	}
	sort.Slice(out, func(i, j int) bool {
		a, _ := out[i].parts()
		b, _ := out[j].parts()
		for n := range a {
			if a[n] != b[n] {
				return a[n] > b[n]
			}
		}
		return false
	})
	return out, nil
}
