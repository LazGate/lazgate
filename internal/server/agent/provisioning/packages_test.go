package provisioning

import (
	"context"
	"errors"
	"laz/internal/common/firewall"
	"strings"
	"testing"
)

func TestPackagePreparation(t *testing.T) {
	for _, tc := range []struct {
		name                                      string
		missing, refreshFailure, candidateFailure bool
	}{
		{name: "installed"}, {name: "install missing", missing: true}, {name: "index failure", refreshFailure: true}, {name: "no candidate", missing: true, candidateFailure: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			refreshes, installs := 0, 0
			run := func(_ context.Context, script string) (string, error) {
				switch {
				case script == InspectPlatform:
					return "ubuntu\n24.04\nx86_64\n6.8.0", nil
				case strings.Contains(script, RefreshPackageIndex):
					refreshes++
					if tc.refreshFailure {
						return "repository DNS failure", errors.New("exit 100")
					}
				case strings.Contains(script, "dpkg-query"):
					if refreshes != 1 {
						t.Fatal("package inspection before refresh")
					}
					if tc.missing {
						return "", errors.New("missing")
					}
				case strings.Contains(script, "apt-cache policy"):
					if tc.candidateFailure {
						return "", errors.New("no candidate")
					}
				case strings.Contains(script, "apt-get install"):
					installs++
				}
				return "", nil
			}
			err := PreparePackages(context.Background(), run, []Dependency{{"curl", []string{"curl"}}})
			if (err != nil) != (tc.refreshFailure || tc.candidateFailure) {
				t.Fatalf("unexpected result %v", err)
			}
			if refreshes != 1 {
				t.Fatalf("refreshes=%d", refreshes)
			}
			expected := 0
			if tc.missing && !tc.refreshFailure && !tc.candidateFailure {
				expected = 1
			}
			if installs != expected {
				t.Fatalf("installs=%d", installs)
			}
		})
	}
}
func TestAcceptedPlanIsNotRecollected(t *testing.T) {
	ctx := WithAcceptedPackagePlan(context.Background(), PackagePlan{Missing: []string{"curl"}})
	refreshed := false
	err := PreparePackages(ctx, func(_ context.Context, script string) (string, error) {
		if script == InspectPlatform || strings.Contains(script, "apt-cache") {
			t.Fatal("repeated discovery")
		}
		if strings.Contains(script, RefreshPackageIndex) {
			refreshed = true
		}
		if strings.Contains(script, "apt-get install") && !refreshed {
			t.Fatal("install before refresh")
		}
		return "", nil
	}, []Dependency{{"curl", []string{"curl"}}})
	if err != nil || !refreshed {
		t.Fatal(err)
	}
}

func TestBootstrapRejectsUnsupportedPythonBeforeAgentInstallation(t *testing.T) {
	expected := errors.New("unsupported Python runtime")
	checked := false
	run := func(_ context.Context, script string) (string, error) {
		if script == InspectPlatform {
			return "ubuntu\n20.04\nx86_64\n5.4.0", nil
		}
		if script == VerifyPythonRuntime {
			checked = true
			return "Python 3.8 or newer is required", expected
		}
		return "", nil
	}
	if err := PrepareBootstrapAccess(context.Background(), run); !errors.Is(err, expected) || !checked {
		t.Fatalf("Python requirement ignored: %v", err)
	}
	stage := DependencyStage([]Dependency{{"python3", []string{"python3"}}})
	if !strings.Contains(stage.Actions[0].Verify, VerifyPythonRuntime) {
		t.Fatal("checkpoint verification omits Python requirement")
	}
}

func TestBootstrapRequiresHookCheckAfterNFTInstall(t *testing.T) {
	ctx := WithAcceptedPackagePlan(context.Background(), PackagePlan{Missing: []string{"nftables"}})
	installed, verified := false, false
	conflict := errors.New("nonstandard hook")
	err := PrepareBootstrapAccess(ctx, func(_ context.Context, script string) (string, error) {
		switch {
		case script == firewall.CheckStockUFWHooks:
			if !verified {
				t.Fatal("hooks checked before nft was verified")
			}
			return "", conflict
		case strings.Contains(script, "apt-get install") && strings.Contains(script, "nftables"):
			installed = true
		case script == "command -v 'nft'":
			verified = installed
		}
		return "", nil
	})
	if !errors.Is(err, conflict) {
		t.Fatalf("hook failure not propagated: %v", err)
	}
}
