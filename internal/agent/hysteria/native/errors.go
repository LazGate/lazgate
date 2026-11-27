package native

import (
	"errors"
	"syscall"
)

// Keep the original diagnostic text; callers can classify the native cause.
type addressInUseError struct{ error }

func (e *addressInUseError) Unwrap() error { return e.error }

func (e *addressInUseError) Is(target error) bool { return target == syscall.EADDRINUSE }

var ErrEmptyStatus = errors.New("systemd returned an empty service status")
