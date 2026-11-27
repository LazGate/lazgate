package native

import (
	"fmt"
)

type InterfaceApplyError struct{ Err error }

func (e *InterfaceApplyError) Error() string {
	return fmt.Sprintf("set AmneziaWG interface parameters: %v", e.Err)
}

func (e *InterfaceApplyError) Unwrap() error { return e.Err }
