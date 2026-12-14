package installer

import (
	"encoding/json"
	"fmt"
	"io"
	"laz/internal/common/util"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

type ufwReceipt struct {
	Unobserved       string    `json:"unobserved,omitempty"`
	Verified         []string  `json:"verified,omitempty"`
	Plan             *ufwPlan  `json:"plan,omitempty"`
	FailedCheck      string    `json:"failed_check,omitempty"`
	PackageInstalled bool      `json:"package_installed,omitempty"`
	Reason           string    `json:"reason,omitempty"`
	ID               util.UUID `json:"id"`
	Operation        util.UUID `json:"operation"`
	Phase            string    `json:"phase"`
	Deadline         int64     `json:"deadline"`
	Error            string    `json:"error,omitempty"`
}

func (e *Engine) ufwReceipt() (*ufwReceipt, error) {
	b, err := os.ReadFile(filepath.Join(e.dir, "ufw.json"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var rec ufwReceipt
	if err = json.Unmarshal(b, &rec); err != nil {
		return nil, err
	}
	if rec.Operation != e.state.ID {
		return nil, fmt.Errorf("UFW receipt belongs to another operation")
	}
	return &rec, nil
}

// Control runs from the installed, root-owned bootstrap binary. The watchdog
// can therefore recover on boot without the HTTP service or its temp directory.
func UFWControl(args []string, input io.Reader) error {
	if os.Geteuid() != 0 {
		return fmt.Errorf("UFW control requires root")
	}
	dir, err := os.MkdirTemp(StateDir, "ufw-control-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	for _, name := range []string{"ufw_activation.py", "ufw_transaction.py", "runner.py", "probe_key.py", "inspect-ufw.sh", "migration-baseline.py"} {
		b, err := assets.ReadFile(name)
		if err != nil {
			return err
		}
		if err = os.WriteFile(filepath.Join(dir, name), b, 0600); err != nil {
			return err
		}
	}
	cmd := exec.Command("/usr/bin/python3", append([]string{filepath.Join(dir, "ufw_activation.py")}, args...)...)
	if args[0] == "uninstall" {
		// Pass the shell's host lock as fd 3. Python validates the file
		// identity before adopting it as the lifecycle lock.
		hostLock := os.NewFile(7, "host-lock")
		if hostLock == nil {
			return fmt.Errorf("uninstall requires the host lock")
		}
		defer hostLock.Close()
		cmd.ExtraFiles = []*os.File{hostLock}
	}
	cmd.Stdin = input
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func (r *ufwReceipt) pending() bool {
	return r != nil && r.Phase == "waiting" && time.Now().Unix() < r.Deadline
}
