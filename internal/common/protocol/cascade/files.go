package cascade

const Directory = "/etc/lazgate-cascade"
const SchemaVersion = 1

// LinuxSource selects traffic of one explicitly enrolled VPN installation.
type LinuxSource struct {
	Name      string `json:"name"`
	Interface string `json:"interface"`
	LocalUser string `json:"local_user,omitempty"`
	Policy    Policy `json:"policy"`
}

type Participant struct {
	Version int         `json:"version"`
	Source  LinuxSource `json:"source"`
	IPv6    bool        `json:"outgoing_ipv6"`
}

var Participants = []struct{ Link, Target, Name, Interface, User string }{
	{"awg0.conf", "/etc/lazgate-amnezia-agent/cascade-routing.json", "amnezia", "awg0", ""},
	{"masque0.conf", "/etc/lazgate-masque-agent/cascade-routing.json", "masque", "masque0", "masque"},
}
