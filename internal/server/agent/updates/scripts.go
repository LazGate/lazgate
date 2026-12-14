package updates

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"laz/deploy"
	"laz/internal/common/firewall"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning/uninstall"
)

//go:embed executor.py
var executorBody string

var executorSource = func() string {
	script, err := json.Marshal(firewall.InspectUFW)
	if err != nil {
		panic(err)
	}
	transaction, err := json.Marshal(firewall.ActivationSource)
	if err != nil {
		panic(err)
	}
	repair, _ := json.Marshal(deploy.AWGRepair + "\n" + deploy.AWGHookRepair)
	return "AWG_REPAIR = " + string(repair) + "\nimport types\nufw_txn=types.ModuleType('ufw_transaction')\nexec(" + string(transaction) + ",ufw_txn.__dict__)\nINSPECT_UFW = " + string(script) + "\n" + executorBody
}()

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
		command += " " + util.ShellQuote(arg)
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

// Every poll must also work during an interrupted launch, before on-host scripts exist.
var controlSource = sync.OnceValue(func() string {
	var payload bytes.Buffer
	w := zlib.NewWriter(&payload)
	lifecycle, _ := json.Marshal(uninstall.PythonSource())
	_, _ = w.Write([]byte("import sys,types\nlifecycle=types.ModuleType('lifecycle')\nexec(" + string(lifecycle) + ",lifecycle.__dict__)\nsys.modules['lifecycle']=lifecycle\n" + executorSource))
	_ = w.Close()
	return "import base64,zlib\nexec(zlib.decompress(base64.b64decode('" + base64.StdEncoding.EncodeToString(payload.Bytes()) + "')))"
})

const missingControlSource = "LAZGATE_CONTROL_SOURCE_REQUIRED"

// Launch saves these two files before starting the worker. Execute only the
// exact verified bytes, including when a panel upgrade overlaps a remote job.
var pageSource = sync.OnceValue(func() string {
	lifecycle := uninstall.PythonSource()
	return fmt.Sprintf(`import hashlib, pathlib, sys, types
directory = pathlib.Path('/var/lib/lazgate/updates', sys.argv[2])
def verified(name, size, checksum):
    try:
        with (directory / name).open('rb') as stream:
            body = stream.read(size + 1)
    except FileNotFoundError:
        return None
    if len(body) == size and hashlib.sha256(body).hexdigest() == checksum:
        return body
executor = verified('executor.py', %d, '%x')
lifecycle = verified('lifecycle.py', %d, '%x')
if executor is None or lifecycle is None:
    print('%s')
else:
    module = types.ModuleType('lifecycle')
    exec(lifecycle, module.__dict__)
    sys.modules['lifecycle'] = module
    exec(executor)
`, len(executorSource), sha256.Sum256([]byte(executorSource)), len(lifecycle), sha256.Sum256([]byte(lifecycle)), missingControlSource)
})

func ControlScript(id util.UUID, action string, through ...int64) (string, error) {
	if action == "observe" || action == "journal-ack" {
		return controlScript(pageSource(), id, action, through...)
	}
	return StandaloneControlScript(id, action, through...)
}

// StandaloneControlScript also observes preparations that predate the installed scripts.
func StandaloneControlScript(id util.UUID, action string, through ...int64) (string, error) {
	return controlScript(controlSource(), id, action, through...)
}

func (s *Service) ReadJournalPage(ctx context.Context, node, id util.UUID, action string, through ...int64) (string, error) {
	script, err := ControlScript(id, action, through...)
	if err != nil {
		return "", err
	}
	out, err := s.Run(ctx, node, script)
	if err != nil || strings.TrimSpace(out) != missingControlSource {
		return out, err
	}
	script, err = StandaloneControlScript(id, action, through...)
	if err != nil {
		return "", err
	}
	return s.Run(ctx, node, script)
}

func controlScript(source string, id util.UUID, action string, through ...int64) (string, error) {
	if id.IsZero() {
		return "", errors.New("missing update identity")
	}
	switch action {
	case "journal-ack":
		if len(through) != 1 || through[0] < 0 {
			return "", errors.New("invalid journal acknowledgement")
		}
		return pythonScript(source, "journal-ack", id.String(), fmt.Sprint(through[0])), nil
	case "observe", "confirm", "ack", "receipt", "fail-confirmation":
	default:
		return "", errors.New("unsupported update control action")
	}
	return pythonScript(source, action, id.String()), nil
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
	return pythonScript(controlSource(), action, id.String(), attempt.String()), nil
}
