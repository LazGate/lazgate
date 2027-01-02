// Package uninstall defines the durable host component contract. It never
// removes node registrations or derives consumers from control-plane records.
package uninstall

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

const Directory = "/var/lib/lazgate"
const RegistryPath = Directory + "/components.json"
const HostLock = "/run/lazgate-host.lock"

type Component string

const (
	Shoes         Component = "shoes"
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
	case Shoes, Hysteria, Amnezia, Masque, Cascade, Caddy, AmneziaTools, AmneziaModule:
		return true
	}
	return false
}

type Version string

var versionPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

func (v Version) Path(c Component) (string, error) {
	if !c.Valid() {
		return "", errors.New("invalid component")
	}
	if !versionPattern.MatchString(string(v)) {
		return "", errors.New("invalid uninstaller version")
	}
	for _, part := range strings.Split(string(v), ".") {
		if _, err := strconv.ParseUint(part, 10, 64); err != nil {
			return "", err
		}
	}
	return Directory + "/uninstallers/" + string(c) + "/" + string(v) + ".sh", nil
}
