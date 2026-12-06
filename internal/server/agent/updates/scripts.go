package updates

import (
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning/uninstall"
)

//go:embed executor.py
var executorSource string

func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
func pythonSource() string {
	source, _ := json.Marshal(uninstall.PythonSource())
	executor, _ := json.Marshal(executorSource)
	return "EXECUTOR_SOURCE=" + string(executor) + "\nLIFECYCLE_SOURCE=" + string(source) + "\nimport sys,types\nlifecycle=types.ModuleType('lifecycle')\nexec(" + string(source) + ",lifecycle.__dict__)\nsys.modules['lifecycle']=lifecycle\n" + executorSource
}

// pythonScript keeps source on stdin. Even one argument larger than 128 KiB
// can fail execve on Linux, independently of the aggregate ARG_MAX limit.
func pythonScript(source string, args ...string) string {
	delimiter := "LAZGATE_UPDATE_PYTHON"
	for strings.Contains("\n"+source+"\n", "\n"+delimiter+"\n") {
		delimiter += "_"
	}
	command := "python3 -"
	for _, arg := range args {
		command += " " + quote(arg)
	}
	return command + " <<'" + delimiter + "'\n" + source + "\n" + delimiter + "\n"
}

func InventoryScript() string { return pythonScript(pythonSource(), "inventory") }
func LaunchScript(p Plan, base string) (string, error) {
	if p.ID.IsZero() {
		return "", errors.New("missing update identity")
	}
	raw, e := json.Marshal(p)
	if e != nil {
		return "", e
	}
	source := pythonSource()
	source = strings.Replace(source, "if __name__ == '__main__':\n    main()", "", 1)
	executor, _ := json.Marshal(executorSource)
	lifecycle, _ := json.Marshal(uninstall.PythonSource())
	url, _ := json.Marshal(base)
	source += "\nimport base64\nwith life.locked():\n    launch(json.loads(base64.b64decode('" + base64.StdEncoding.EncodeToString(raw) + "')), " + string(url) + ", " + string(executor) + ", " + string(lifecycle) + ")\n"
	return pythonScript(source), nil
}
func ControlScript(id util.UUID, action string, through ...int64) (string, error) {
	if id.IsZero() {
		return "", errors.New("missing update identity")
	}
	switch action {
	case "journal-ack":
		if len(through) != 1 || through[0] < 0 {
			return "", errors.New("invalid journal acknowledgement")
		}
		return pythonScript(pythonSource(), "journal-ack", id.String(), fmt.Sprint(through[0])), nil
	case "observe", "confirm", "ack", "receipt", "fail-confirmation":
	default:
		return "", errors.New("unsupported update control action")
	}
	return pythonScript(pythonSource(), action, id.String()), nil
}

func ResumeScript(id, attempt util.UUID) (string, error) {
	if id.IsZero() || attempt.IsZero() {
		return "", errors.New("missing release attempt identity")
	}
	return pythonScript(pythonSource(), "resume", id.String(), attempt.String()), nil
}

func AttemptControlScript(id, attempt util.UUID, action string) (string, error) {
	if id.IsZero() {
		return "", errors.New("missing update identity")
	}
	switch action {
	case "confirm", "ack", "receipt", "fail-confirmation":
	default:
		return "", errors.New("unsupported attempt control action")
	}
	return pythonScript(pythonSource(), action, id.String(), attempt.String()), nil
}
