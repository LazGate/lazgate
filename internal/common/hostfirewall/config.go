package hostfirewall

import (
	"context"
	"fmt"

	"gopkg.in/yaml.v3"

	"laz/internal/common/util"
)

// ReadInstalledNetworkConfig opens the fixed /etc directory and its config
// without following symlinks. Check the same descriptors that supply the data.
func ReadInstalledNetworkConfig(ctx context.Context, run RunCommand, directory, filename, owner string) (string, error) {
	const source = `import os,pwd,stat,sys
directory,name,owner=sys.argv[1:]
def check(fd):
 s=os.fstat(fd)
 if s.st_uid and s.st_uid!=pwd.getpwnam(owner).pw_uid or s.st_mode & 0o022:
  sys.exit('Untrusted network configuration: '+directory)
 return s
flags=os.O_NOFOLLOW|os.O_RDONLY
try:
 d=os.open('/etc/'+directory, flags|os.O_DIRECTORY)
except FileNotFoundError:
 sys.exit(0)
check(d)
fd=os.open(name,flags|os.O_NONBLOCK,dir_fd=d)
s=check(fd)
if not stat.S_ISREG(s.st_mode) or not 0<s.st_size<=1048576:
 sys.exit('Invalid network configuration: '+directory)
with os.fdopen(fd,'rb') as f:
 data=f.read(1048577)
 if len(data)!=s.st_size: sys.exit('Network configuration changed: '+directory)
 sys.stdout.buffer.write(data)
`
	return run(ObservationContext(ctx), "python3 -I -c "+util.ShellQuote(source)+" "+util.ShellQuote(directory)+" "+util.ShellQuote(filename)+" "+util.ShellQuote(owner))
}

// InstalledAgentEndpoints collects the management addresses of all co-located
// agents. An update of one agent must also preserve the others' connectivity.
func InstalledAgentEndpoints(ctx context.Context, run RunCommand) ([]FirewallEndpoint, error) {
	var result []FirewallEndpoint
	for _, profile := range []string{"hysteria", "amnezia", "masque", "shoes"} {
		dir := "lazgate-" + profile + "-agent"
		raw, err := ReadInstalledNetworkConfig(ctx, run, dir, "config.yaml", dir)
		if err != nil {
			return nil, err
		}
		if raw == "" {
			continue
		}
		var cfg struct {
			ServerURL string `yaml:"server_url"`
			GRPC      string `yaml:"agent_grpc_target"`
		}
		if err := yaml.Unmarshal([]byte(raw), &cfg); err != nil {
			return nil, fmt.Errorf("invalid %s agent configuration", profile)
		}
		http, err := firewallURLTarget(cfg.ServerURL)
		if err != nil || cfg.GRPC == "" {
			return nil, fmt.Errorf("missing or invalid %s management endpoint", profile)
		}
		result = append(result, FirewallEndpoint{Address: http, Reason: profile + " management HTTP(S)"}, FirewallEndpoint{Address: cfg.GRPC, Reason: profile + " management gRPC"})
	}
	return result, nil
}

func PanelHTTPEndpoint(raw string) (FirewallEndpoint, error) {
	target, err := firewallURLTarget(raw)
	return FirewallEndpoint{Address: target, Reason: "Panel management HTTP(S)"}, err
}
