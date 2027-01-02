// Package agentlayout defines the installation namespace shared by installers
// and agent binaries. VPN services themselves retain their native names.
package agentlayout

type Layout string

const (
	Shoes    Layout = "lazgate-shoes-agent"
	Hysteria Layout = "lazgate-hysteria-agent"
	Amnezia  Layout = "lazgate-amnezia-agent"
	Masque   Layout = "lazgate-masque-agent"
)

func (l Layout) Name() string      { return string(l) }
func (l Layout) ConfigDir() string { return "/etc/" + l.Name() }
func (l Layout) Config() string    { return l.ConfigDir() + "/config.yaml" }
func (l Layout) StateDir() string  { return "/var/lib/" + l.Name() }
func (l Layout) Unit() string      { return l.Name() + ".service" }
func (l Layout) Binary() string    { return "/usr/local/bin/" + l.Name() }

func ForType(kind string) (Layout, bool) {
	switch kind {
	case "shoes":
		return Shoes, true
	case "hysteria2":
		return Hysteria, true
	case "amneziawg":
		return Amnezia, true
	case "masque":
		return Masque, true
	default:
		return "", false
	}
}
