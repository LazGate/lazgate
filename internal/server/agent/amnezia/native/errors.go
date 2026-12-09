package native

import (
	"strings"
)

type ConnectionError struct{ Err error }

func (e *ConnectionError) Error() string { return e.Err.Error() }

func (e *ConnectionError) Unwrap() error { return e.Err }

// ConfigurationDecodeError distinguishes a readable but invalid file from a failed command.
type ConfigurationDecodeError struct{ message string }

func (e *ConfigurationDecodeError) Error() string { return e.message }

type FailureKind string

// FailureCode decodes native installer markers; step-dependent fallbacks belong to the caller.
func FailureCode(err error) FailureKind {
	if err == nil {
		return ""
	}
	for _, code := range []string{"INSTALLER_DOWNLOAD_FAILED", "INSTALLER_CHECKSUM_FAILED", "UNSUPPORTED_OS", "UNSUPPORTED_KERNEL", "MISSING_KERNEL_HEADERS", "DKMS_BUILD_FAILED", "REBOOT_TIMEOUT", "SSH_CONNECTION_FAILED", "AWG_INTERFACE_FAILED", "FIREWALL_CONFIGURATION_FAILED", "AGENT_INSTALL_FAILED", "AGENT_CONNECTION_FAILED", "INSTALLER_FAILED"} {
		if strings.Contains(err.Error(), code) {
			return FailureKind(code)
		}
	}

	return ""
}
