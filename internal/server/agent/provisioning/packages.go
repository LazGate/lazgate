package provisioning

import (
	"context"
	"fmt"
	"laz/internal/common/firewall"
	"laz/internal/common/util"
	"slices"
	"strings"
	"time"
)

// Package preparation is shared by all server installers. Only APT platforms
// are supported; a protocol may impose narrower release/kernel requirements.
const RunningKernelHeaders = "@running-kernel-headers"

const RefreshPackageIndex = "apt-get -o APT::Update::Error-Mode=any update"
const InspectPlatform = `set -eu
. /etc/os-release
printf '%s\n' "$ID" "$VERSION_ID" "$(uname -m)" "$(uname -r)"
test "$(id -u)" = 0
test -d /run/systemd/system
command -v systemctl >/dev/null
command -v apt-get >/dev/null
command -v apt-cache >/dev/null
command -v dpkg-query >/dev/null
case "$ID" in debian|ubuntu) ;; *) echo 'Unsupported package platform' >&2; exit 1;; esac
`

// The host update journal uses sqlite3 and shlex.join (Python 3.8+).
const VerifyPythonRuntime = `python3 -c 'import sys,sqlite3; sys.exit(0 if sys.version_info >= (3,8) else "Python 3.8 or newer is required")'`

type Platform struct {
	OS           string    `json:"os"`
	Release      string    `json:"release"`
	Architecture string    `json:"architecture"`
	Kernel       string    `json:"kernel"`
	ObservedAt   time.Time `json:"observed_at"`
	Source       string    `json:"source"`
}
type Dependency struct {
	Package  string
	Commands []string
}
type PackagePlan struct {
	Platform Platform `json:"platform"`
	Missing  []string `json:"missing"`
}
type RunCommand func(context.Context, string) (string, error)

var BaseDependencies = []Dependency{
	{"ca-certificates", nil}, {"curl", []string{"curl"}},
	{"sudo", []string{"sudo", "visudo"}}, {"iproute2", []string{"ss", "ip"}},
	{"coreutils", []string{"sha256sum", "install", "mktemp"}},
	{"passwd", []string{"useradd", "usermod"}},
	{"util-linux", []string{"flock"}},
	{"python3", []string{"python3"}},
}

// PlanPackages refreshes even if nothing is missing. No packages are installed
// and no repositories are added here. Missing diagnostics remain blocking.
func PlanPackages(ctx context.Context, run RunCommand, dependencies []Dependency) (PackagePlan, error) {
	var plan PackagePlan
	out, err := run(withActionName(ctx, "Inspect platform"), InspectPlatform)
	if err != nil {
		return plan, fmt.Errorf("inspect platform: %s: %w", out, err)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) < 4 {
		return plan, fmt.Errorf("incomplete platform observation")
	}
	plan.Platform = Platform{lines[0], lines[1], lines[2], lines[3], time.Now().UTC(), "SSH /etc/os-release and uname"}
	if out, err = run(withActionName(ctx, "Refresh package index"), "set -eu\n"+RefreshPackageIndex); err != nil {
		return plan, fmt.Errorf("refresh package index: %s: %w", out, err)
	}
	err = plan.AddDependencies(ctx, run, dependencies...)
	return plan, err
}

// AddDependencies checks conditional requirements against the refreshed index.
func (plan *PackagePlan) AddDependencies(ctx context.Context, run RunCommand, dependencies ...Dependency) error {
	for _, dep := range dependencies {
		if dep.Package == RunningKernelHeaders {
			dep.Package = "linux-headers-" + plan.Platform.Kernel
		}
		script := "set -eu\ndpkg-query -W -f='${Status}' " + util.ShellQuote(dep.Package) + " 2>/dev/null | grep -qx 'install ok installed'\n"
		for _, cmd := range dep.Commands {
			script += "command -v " + util.ShellQuote(cmd) + " >/dev/null\n"
		}
		if _, err := run(withActionName(ctx, "Check installed dependency"), script); err == nil {
			continue
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		script = "set -eu\ncandidate=$(LC_ALL=C apt-cache policy " + util.ShellQuote(dep.Package) + " | awk '/Candidate:/ {print $2}')\ntest -n \"$candidate\" && test \"$candidate\" != '(none)'\n"
		if out, err := run(withActionName(ctx, "Check dependency candidate"), script); err != nil {
			return fmt.Errorf("package %s has no installable candidate: %s: %w", dep.Package, out, err)
		}
		plan.Missing = append(plan.Missing, dep.Package)
	}
	return nil
}

// PreparePackages always refreshes at the start of installation, including a
// resumed bootstrap. apt installs only absent dependencies and verifies commands.
func PreparePackages(ctx context.Context, run RunCommand, dependencies []Dependency) error {
	if HasStages(ctx) {
		return RunStage(ctx, run, DependencyStage(dependencies))
	}
	plan, accepted := ctx.Value(acceptedPackagePlanKey{}).(PackagePlan)
	if accepted {
		if out, err := run(withActionName(ctx, "Refresh package index"), "set -eu\n"+RefreshPackageIndex); err != nil {
			return fmt.Errorf("refresh package index: %s: %w", out, err)
		}
	} else {
		var err error
		plan, err = PlanPackages(ctx, run, dependencies)
		if err != nil {
			return err
		}
	}
	if len(plan.Missing) > 0 {
		args := make([]string, len(plan.Missing))
		for i, p := range plan.Missing {
			args[i] = util.ShellQuote(p)
		}
		out, err := run(withActionName(ctx, "Install dependencies"), "set -eu\nDEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends "+strings.Join(args, " "))
		if err != nil {
			return fmt.Errorf("install dependencies: %s: %w", out, err)
		}
	}
	for _, dep := range dependencies {
		for _, cmd := range dep.Commands {
			if cmd == "python3" {
				if out, err := run(withActionName(ctx, "Verify Python runtime"), VerifyPythonRuntime); err != nil {
					return fmt.Errorf("verify Python runtime: %s: %w", out, err)
				}
			}
			if out, err := run(withActionName(ctx, "Verify dependency - "+cmd), "command -v "+util.ShellQuote(cmd)); err != nil {
				return fmt.Errorf("verify %s: %s: %w", cmd, out, err)
			}
		}
	}
	return nil
}

type acceptedPackagePlanKey struct{}

// WithAcceptedPackagePlan is populated only from the server admission cache.
// A client-supplied JSON snapshot must never call this function.
func WithAcceptedPackagePlan(ctx context.Context, plan PackagePlan) context.Context {
	return context.WithValue(ctx, acceptedPackagePlanKey{}, plan)
}

// Bootstrap installs only the tools needed to establish persistent management
// access and durable provenance. The full protocol dependencies are installed after the upgrade phase.
func PrepareBootstrapAccess(ctx context.Context, run RunCommand) error {
	if _, err := run(ctx, ArchitectureCheck); err != nil {
		return err
	}
	if err := recheckUFWPolicy(ctx, run); err != nil {
		return err
	}
	dependencies := []Dependency{{"sudo", []string{"sudo", "visudo"}}, {"passwd", []string{"useradd"}}, {"coreutils", []string{"install", "base64"}}, {"util-linux", []string{"flock"}}, {"python3", []string{"python3"}}}
	// The bootstrap boundary precedes persistent SSH access and may lack flock.
	// It remains synchronous, journalled and restricted to access prerequisites.
	if HasStages(ctx) {
		if _, err := run(WithActionName(ctx, "Check and recover package manager state"), "set -eu\n"+PackageRecovery); err != nil {
			return err
		}
		ctx = context.WithValue(ctx, stageContextKey{}, (*stageContext)(nil))
	}
	// Reuse only the accepted subset needed for management access.
	full := AcceptedPackagePlan(ctx)
	checkHooks := full != nil && slices.Contains(full.Missing, "nftables")
	if checkHooks {
		dependencies = append(dependencies, NFTDependency())
	}
	if full != nil {
		plan := *full
		plan.Missing = nil
		for _, missing := range full.Missing {
			for _, dep := range dependencies {
				if missing == dep.Package {
					plan.Missing = append(plan.Missing, missing)
				}
			}
		}
		ctx = WithAcceptedPackagePlan(ctx, plan)
	}
	if err := PreparePackages(ctx, run, dependencies); err != nil {
		return err
	}
	if checkHooks {
		_, err := run(ObservationContext(ctx), firewall.CheckStockUFWHooks)
		if err != nil {
			return fmt.Errorf("UFW hooks: %w", err)
		}
	}
	return nil
}

func AcceptedPackagePlan(ctx context.Context) *PackagePlan {
	plan, ok := ctx.Value(acceptedPackagePlanKey{}).(PackagePlan)
	if !ok {
		return nil
	}
	return &plan
}

func NFTDependency() Dependency { return Dependency{"nftables", []string{"nft"}} }
