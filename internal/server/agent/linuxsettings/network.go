// Package linuxsettings manages optional host settings independently of VPN configuration.
package linuxsettings

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
)

//go:embed network.py
var helper []byte

type Plan struct {
	Interface string                    `json:"interface"`
	Snapshot  json.RawMessage           `json:"snapshot"`
	Changes   map[string]map[string]any `json:"changes"`
	Confirmed bool                      `json:"confirmed"`
	Disable   bool                      `json:"disable"`
}
type Result struct {
	Status   string          `json:"status"`
	Warnings []string        `json:"warnings"`
	Actual   json.RawMessage `json:"actual,omitempty"`
}
type Run func(context.Context, string) (string, error)

var ErrUnconfirmed = errors.New("network recovery unconfirmed")
var ErrRejected = errors.New("network settings rejected")

func call(ctx context.Context, run Run, action string, id util.UUID, request, out any) error {
	body, err := json.Marshal(request)
	if err != nil {
		return err
	}
	// Keep the entire request on stdin. The autonomous worker takes the common host lock.
	source := string(helper)
	if request != nil {
		source = "import sys\nsys.argv.append('" + base64.StdEncoding.EncodeToString(body) + "')\n" + source
	}
	script := provisioning.ShellInput("python3 - "+action+" "+id.String(), source)
	raw, err := run(provisioning.DetachedControlContext(ctx), script)
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(raw), out)
}

func Inspect(ctx context.Context, run Run, name string, buffer int) (json.RawMessage, error) {
	var info json.RawMessage
	err := call(ctx, run, "inspect", util.New(), map[string]any{"interface": name, "buffer": buffer}, &info)
	return info, err
}

func Apply(parent context.Context, run Run, verify func(context.Context) error, owner util.UUID, p Plan) (res Result, err error) {
	if owner.IsZero() || !p.Confirmed || p.Interface == "" || len(p.Snapshot) == 0 || p.Disable != (len(p.Changes) == 0) {
		return res, ErrRejected
	}
	op := util.New()
	ctx, cancel := context.WithTimeout(parent, 95*time.Second)
	defer cancel()
	req := struct {
		Plan
		Owner  util.UUID `json:"owner"`
		Helper []byte    `json:"helper"`
	}{p, owner, helper}
	defer func() {
		if err == nil {
			return
		}
		// A broken SSH connection may also mean the confirmation reply was lost.
		check, stop := context.WithTimeout(context.WithoutCancel(parent), 15*time.Second)
		defer stop()
		var receipt Result
		if call(check, run, "rollback", op, nil, &receipt) == nil {
			switch receipt.Status {
			case "confirmed":
				res, err = receipt, nil
				return
			case "restored", "not-armed":
				err = ErrRejected
				return
			}
		}
		err = ErrUnconfirmed
	}()
	if err = call(ctx, run, "begin", op, req, &res); err != nil {
		return
	}
	if res.Status != "armed" {
		return res, ErrRejected
	}
	for {
		if err = call(ctx, run, "status", op, nil, &res); err != nil {
			return
		}
		if res.Status == "applied" {
			break
		}
		if res.Status != "pending" {
			return res, ErrRejected
		}
		select {
		case <-ctx.Done():
			return res, ctx.Err()
		case <-time.After(time.Second):
		}
	}
	if err = verify(ctx); err != nil {
		return
	}
	if err = call(ctx, run, "commit", op, nil, &res); err == nil && res.Status != "confirmed" {
		err = ErrRejected
	}
	return
}
