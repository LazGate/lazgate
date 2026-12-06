package firewall

import (
	_ "embed"
	"fmt"
	"strings"

	"laz/internal/common/util"
)

//go:embed ufw_change.py
var changeUFWPython string

// UFWChangePythonSource packages the same executor with the host lifecycle.
func UFWChangePythonSource() string { return changeUFWPython }

// UFWRuleChangeScript renders one scoped live and persistent rule change.
// A caller must persist intent and provenance under the host lock, pass the
// checked rules-file digest, verify SSH, and retain an independent recovery
// path. The marker alone does not establish ownership.
func UFWRuleChangeScript(flow Flow, fileDigest [32]byte, marker util.UUID, remove bool) (string, error) {
	args, err := AllowArguments(flow)
	if err != nil {
		return "", err
	}
	if fileDigest == [32]byte{} || marker.IsZero() {
		return "", fmt.Errorf("UFW rule file fingerprint and resource identity are required")
	}
	args = append(args, "comment", "lazgate-"+marker.String())
	operation := "append"
	if remove {
		operation = "remove"
		if flow.Direction == Routed {
			args = append([]string{"route", "delete"}, args[1:]...)
		} else {
			args = append([]string{"delete"}, args...)
		}
	}
	return fmt.Sprintf("LC_ALL=C /usr/bin/python3 - %s %d %x %s <<'LAZGATE_UFW_CHANGE'\n%s\nLAZGATE_UFW_CHANGE\n",
		operation, flow.Family, fileDigest, strings.Join(args, " "), changeUFWPython), nil
}
