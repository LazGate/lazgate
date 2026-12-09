package provisioning

import (
	"context"
	_ "embed"
	"errors"
	"laz/internal/common/digest"
	"regexp"
	"strings"

	"laz/internal/common/hostlock"
	"laz/internal/common/util"
)

//go:embed operation_marker.py
var operationMarkerSource string

var operationMarkerKind = regexp.MustCompile(`^[a-z][a-z0-9]*(\.[a-z][a-z0-9_]*)+$`)

// OperationMarkerScript operates on the VPS under the common host lock.
// A database admission is not evidence that the remote marker changed.
// The previous ID is allowed only for explicit, reconciled ownership transfer.
func OperationMarkerScript(action, kind string, id util.UUID, previous ...util.UUID) (string, error) {
	if !operationMarkerKind.MatchString(kind) || id.IsZero() {
		return "", errors.New("invalid operation marker identity")
	}
	switch action {
	case "claim", "check", "finish", "remove", "retire", "replace", "inspect", "probe":
	default:
		return "", errors.New("invalid operation marker action")
	}
	if len(previous) > 1 || len(previous) == 1 && ((action != "claim" && action != "replace") || previous[0].IsZero()) {
		return "", errors.New("invalid operation marker transfer")
	}
	args := util.ShellQuote(action) + " " + util.ShellQuote(kind) + " " + util.ShellQuote(id.String())
	if len(previous) == 1 {
		args += " " + util.ShellQuote(previous[0].String())
	}
	lock := hostlock.Script
	if action == "check" || action == "probe" {
		lock = "set -eu\numask 077\n"
	}
	if strings.HasPrefix(kind, "release.") || kind == "vpn.cleanup" || kind == "hysteria2.uninstall" {
		lock = "LAZGATE_ALLOW_UPDATE_CLEANUP=1\nexport LAZGATE_ALLOW_UPDATE_CLEANUP\n" + lock
	}
	return "(\n" + lock + "python3 - " + args + " <<'LAZGATE_OPERATION_MARKER'\n" + operationMarkerSource + "\nLAZGATE_OPERATION_MARKER\n)\n", nil
}

type operationMarkerContextKey struct{}
type operationMarkerContext struct {
	Kind string
	ID   util.UUID
}

func WithOperationMarker(ctx context.Context, kind string, id util.UUID) context.Context {
	return context.WithValue(ctx, operationMarkerContextKey{}, operationMarkerContext{Kind: kind, ID: id})
}

// Bind a retried claim to the exact remote generation observed before dispatch.
func OperationMarkerClaimScript(action, kind string, id, previous util.UUID, baseline digest.SHA256) (string, error) {
	if baseline.IsZero() {
		return "", errors.New("invalid marker baseline")
	}
	var prior []util.UUID
	if !previous.IsZero() {
		prior = append(prior, previous)
	}
	script, err := OperationMarkerScript(action, kind, id, prior...)
	if err != nil {
		return "", err
	}
	args := ""
	if previous.IsZero() {
		args = " ''"
	}
	return strings.Replace(script, " <<'LAZGATE_OPERATION_MARKER'", args+" "+util.ShellQuote(baseline.String())+" <<'LAZGATE_OPERATION_MARKER'", 1), nil
}
