package cascade

import (
	_ "embed"
	"fmt"
)

const (
	MasqueServerRelease = "v0.2.0+masque.0.15.0"
	MasqueServerPath    = "/usr/local/bin/laz-masque-server"
	MasqueConfigPath    = "/etc/masque/masque.toml"
	MasqueCascadeDropIn = "/etc/systemd/system/laz-masque.service.d/60-lazgate-cascade.conf"
)

var MasqueTransportArgs = fmt.Sprintf("--config %s --transport-socket-mark %d", MasqueConfigPath, TransportMark)

// MasqueTransportCheck performs the same setsockopt/readback as listener
// startup. An older binary rejects the option before routing changes.
var MasqueTransportCheck = MasqueServerPath + " " + MasqueTransportArgs + " check-config"

// The ExecStartPre gate also protects reboots during an interrupted conversion.
var MasqueTransportUnit = SourceDependency + "[Service]\nExecStartPre=+/usr/local/bin/lazgate-cascade-utils verify-transport\nExecStart=\nExecStart=" + MasqueServerPath + " " + MasqueTransportArgs + "\n"

const SourceDependency = `[Unit]
Requires=lazgate-cascade-routing.service
After=lazgate-cascade-routing.service
`

//go:embed masque_release.sh
var DownloadMasqueRelease string
