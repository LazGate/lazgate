// lazgate-updater is the root-owned local bridge for the unprivileged server.
// It accepts only release plans and observation, never arbitrary shell commands.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/updates"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"reflect"
	"strconv"
	"strings"
	"time"
)

var version = "dev"

func run(ctx context.Context, script string) (string, error) {
	cmd := exec.CommandContext(ctx, "/bin/sh", "-s")
	cmd.Stdin = strings.NewReader(script)
	out, e := cmd.Output()
	if e != nil {
		var status *exec.ExitError
		if errors.As(e, &status) {
			return "", fmt.Errorf("host executor: %s", strings.TrimSpace(string(status.Stderr)))
		}
		return "", e
	}
	return string(out), nil
}
func main() {
	show := flag.Bool("version", false, "print version")
	flag.Parse()
	if *show {
		fmt.Println(version)
		return
	}
	if os.Geteuid() != 0 {
		panic("root privileges required")
	}
	if s, e := os.Lstat(updates.SocketPath); e == nil {
		if s.Mode()&os.ModeSocket == 0 {
			panic("unsafe updater socket")
		}
		if e = os.Remove(updates.SocketPath); e != nil {
			panic(e)
		}
	} else if !os.IsNotExist(e) {
		panic(e)
	}
	listener, e := net.Listen("unix", updates.SocketPath)
	if e != nil {
		panic(e)
	}
	group, e := user.LookupGroup("lazgate")
	if e != nil {
		panic(e)
	}
	gid, e := strconv.Atoi(group.Gid)
	if e != nil {
		panic(e)
	}
	if e = os.Chown(updates.SocketPath, 0, gid); e != nil {
		panic(e)
	}
	if e = os.Chmod(updates.SocketPath, 0660); e != nil {
		panic(e)
	}
	server := &http.Server{Handler: controlHandler(updates.Source{Base: os.Getenv("LAZ_AGENT_DOWNLOAD_BASE")}, run), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 12 * time.Minute}
	if e = server.Serve(listener); e != nil {
		panic(e)
	}
}

func controlHandler(source updates.Source, execute func(context.Context, string) (string, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/control" {
			http.Error(w, "unsupported request", 404)
			return
		}
		var req updates.LocalRequest
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, updates.MaxLocalRequestBytes))
		d.DisallowUnknownFields()
		if e := d.Decode(&req); e != nil {
			http.Error(w, "invalid request", 400)
			return
		}
		var script string
		var e error
		switch req.Action {
		case "operation-marker":
			if req.MarkerAction != "claim" && req.MarkerAction != "check" && req.MarkerAction != "finish" && req.MarkerAction != "inspect" && req.MarkerAction != "probe" {
				http.Error(w, "invalid marker action", 400)
				return
			}
			script, e = provisioning.OperationMarkerScript(req.MarkerAction, "release.lazgate", req.ID)
			if req.MarkerAction == "claim" && !req.MarkerBaseline.IsZero() {
				script, e = provisioning.OperationMarkerClaimScript("claim", "release.lazgate", req.ID, util.UUID{}, req.MarkerBaseline)
			}
		case "inventory":
			script = updates.InventoryScript()
		case "launch":
			if req.Plan == nil || len(req.Plan.Components) != 1 || req.Plan.Components[0].Installed.Component != updates.LazGate {
				http.Error(w, "only LazGate self updates are accepted", 400)
				return
			}
			release, err := source.Release(r.Context(), req.Plan.Release.Version)
			if err != nil {
				http.Error(w, err.Error(), 409)
				return
			}
			// Reconstruct from the approved immutable snapshot. Host launch checks it
			// against physical state under the same kernel lock before any mutation.
			rawInventory, err := execute(r.Context(), updates.InventoryScript())
			if err != nil {
				http.Error(w, err.Error(), 409)
				return
			}
			var physical updates.Inventory
			if err = json.Unmarshal([]byte(rawInventory), &physical); err != nil {
				http.Error(w, err.Error(), 409)
				return
			}
			expected, err := updates.Prepare(physical, release, req.Plan.Components[0].Installed.Version, true)
			if err != nil {
				http.Error(w, err.Error(), 409)
				return
			}
			expected.ID = req.Plan.ID
			expected.NodeIDs = req.Plan.NodeIDs
			if !reflect.DeepEqual(expected, *req.Plan) {
				http.Error(w, "release plan does not match trusted source", 409)
				return
			}
			base, err := source.URL(release.Version)
			if err != nil {
				http.Error(w, err.Error(), 409)
				return
			}
			script, e = updates.LaunchScript(expected, base)
		case "journal-ack":
			script, e = updates.StandaloneControlScript(req.ID, req.Action, req.Through)
		case "resume":
			script, e = updates.ResumeScript(req.ID, req.Attempt)
		case "observe":
			script, e = updates.StandaloneControlScript(req.ID, req.Action)
		case "confirm", "ack", "receipt", "fail-confirmation":
			script, e = updates.AttemptControlScript(req.ID, req.Attempt, req.Action)
		default:
			e = errors.New("unsupported update action")
		}
		if e != nil {
			http.Error(w, e.Error(), 400)
			return
		}
		out, e := execute(r.Context(), script)
		if e != nil {
			http.Error(w, e.Error(), 409)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, out)
	})
}
