package provisioning

import (
	_ "embed"
	"encoding/json"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning/uninstall"
)

//go:embed migration_baseline.py
var baselineSource string

func BaselinePython() string {
	source, _ := json.Marshal(uninstall.PythonSource())
	return "import sys,types\nlifecycle=types.ModuleType('lifecycle')\nexec(" + string(source) + ",lifecycle.__dict__)\nsys.modules['lifecycle']=lifecycle\n" + baselineSource
}
func AgentBaselineScript(binary string) string {
	component := ""
	switch binary {
	case "lazgate-hysteria-agent":
		component = "hysteria-agent"
	case "lazgate-amnezia-agent":
		component = "amnezia-agent"
	case "lazgate-shoes-agent":
		component = "shoes-agent"
	case "lazgate-masque-agent":
		component = "masque-agent"
	default:
		panic("invalid baseline component")
	}
	return MigrationBaselineScript(component, "/var/lib/lazgate/release-baselines/"+component+".json", "/usr/local/bin/"+binary)
}

// MigrationBaselineScript transports the embedded executor on stdin. The
// lifecycle source can exceed execve's per-argument size limit.
func MigrationBaselineScript(component, manifest, binary string) string {
	return "python3 - " + util.ShellQuote(component) + " " + util.ShellQuote(manifest) + " " + util.ShellQuote(binary) +
		" <<'LAZGATE_BASELINE_PYTHON'\n" + BaselinePython() + "\nLAZGATE_BASELINE_PYTHON\n"
}
