package common

import (
	"context"
	"errors"
	"strings"
	"syscall"

	pb "laz/generated/nodeproto/agentcommon"
)

type configPhaseError struct {
	phase pb.ServerConfigFailure_Phase
	error
}

func (e configPhaseError) Unwrap() error { return e.error }

func ConfigPhaseError(phase pb.ServerConfigFailure_Phase, err error) error {
	return configPhaseError{phase, err}
}

func ConfigFailure(phase pb.ServerConfigFailure_Phase, port int, err error) *pb.ServerConfigFailure {
	var staged configPhaseError
	if errors.As(err, &staged) {
		phase = staged.phase
	}
	failure := &pb.ServerConfigFailure{Phase: phase}
	detail := strings.ToLower(err.Error())
	switch {
	case phase == pb.ServerConfigFailure_RESTORE:
		// An error from the original apply is not the cause of a failed restore.
	case errors.Is(err, syscall.EADDRINUSE), strings.Contains(detail, "address already in use"):
		failure.Cause = pb.ServerConfigFailure_PORT_IN_USE
		if port > 0 && port <= 65535 {
			failure.UdpPort = uint32(port)
		}
	case errors.Is(err, syscall.EACCES), errors.Is(err, syscall.EPERM), strings.Contains(detail, "permission denied"), strings.Contains(detail, "operation not permitted"):
		failure.Cause = pb.ServerConfigFailure_PERMISSION_DENIED
	case phase == pb.ServerConfigFailure_TLS && strings.Contains(detail, "not covered by the local tls certificate"):
		failure.Cause = pb.ServerConfigFailure_TLS_HOST_MISMATCH
	case errors.Is(err, context.DeadlineExceeded), strings.Contains(detail, "timed out"):
		failure.Cause = pb.ServerConfigFailure_TIMEOUT
	case phase == pb.ServerConfigFailure_VALIDATE, errors.Is(err, syscall.EINVAL), strings.Contains(detail, "invalid argument"):
		failure.Cause = pb.ServerConfigFailure_INVALID_PARAMETERS
	}
	return failure
}
