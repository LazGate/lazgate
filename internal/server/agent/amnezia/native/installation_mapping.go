package native

import (
	"errors"
	"strings"

	"laz/internal/common/util"
)

func decodeBootID(raw string) (string, error) {
	id, err := util.Parse(strings.TrimSpace(raw))
	if err != nil || id.IsZero() {
		return "", errors.New("INSTALLER_FAILED: invalid boot ID")
	}
	return id.String(), nil
}

func decodePrepareBootID(raw string) (string, error) {
	// The final command prints boot_id. Earlier preparation diagnostics must not
	// become part of the identity, even when an executor combines output streams.
	lines := strings.Split(strings.TrimSpace(raw), "\n")
	return decodeBootID(lines[len(lines)-1])
}

func decodeInstallerStatus(raw string) (InstallerStatus, error) {
	fields := strings.Fields(raw)
	if len(fields) != 3 {
		return InstallerStatus{}, errors.New("INSTALLER_FAILED: malformed installer status")
	}
	bootID, err := decodeBootID(fields[0])
	if err != nil {
		return InstallerStatus{}, err
	}
	status := InstallerStatus{BootID: bootID, step: fields[1], exitCode: fields[2]}
	status.RebootStage = fields[1] == "2" || fields[1] == "3"
	switch {
	// The upstream finish step removes setup_state before exiting successfully.
	case (fields[1] == "absent" || fields[1] == "99") && fields[2] == "0":
		status.State = InstallerComplete
	case fields[2] == "running" || (status.RebootStage && fields[2] == "1"):
		status.State = InstallerPending
	}

	return status, nil
}
