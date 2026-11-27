package internal_test

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
)

func TestAgentServerImportBoundaries(t *testing.T) {
	out, err := exec.Command("go", "list", "-json", "laz/internal/common/...", "laz/internal/agent/...", "laz/internal/server/...").CombinedOutput()
	if err != nil {
		t.Fatalf("go list failed: %v\n%s", err, out)
	}
	decoder := json.NewDecoder(strings.NewReader(string(out)))
	for decoder.More() {
		var pkg struct {
			ImportPath string
			Imports    []string
		}
		if err := decoder.Decode(&pkg); err != nil {
			t.Fatal(err)
		}
		for _, imported := range pkg.Imports {
			application := pkg.ImportPath == "laz/internal/server/admin" || pkg.ImportPath == "laz/internal/server/client" || pkg.ImportPath == "laz/internal/server/subscriptions"
			if application && (imported == "net/http" || strings.Contains(imported, "/server/") && (strings.HasSuffix(imported, "/web") || strings.Contains(imported, "/web/"))) {
				t.Errorf("application scenario %s imports HTTP adapter %s", pkg.ImportPath, imported)
			}
			shared := strings.HasPrefix(pkg.ImportPath, "laz/internal/server/common/")
			client := pkg.ImportPath == "laz/internal/server/client" || strings.HasPrefix(pkg.ImportPath, "laz/internal/server/client/")
			subscription := pkg.ImportPath == "laz/internal/server/subscriptions" || strings.HasPrefix(pkg.ImportPath, "laz/internal/server/subscriptions/")
			administrative := imported == "laz/internal/server/admin" || strings.HasPrefix(imported, "laz/internal/server/admin/")
			if (shared || client || subscription) && administrative {
				t.Errorf("package %s depends on administrative scenarios %s", pkg.ImportPath, imported)
			}
			storage := pkg.ImportPath == "laz/internal/server/storage" || strings.HasPrefix(pkg.ImportPath, "laz/internal/server/storage/")
			if storage && (imported == "net/http" || administrative || strings.Contains(imported, "/web")) {
				t.Errorf("storage package %s imports application/HTTP behavior %s", pkg.ImportPath, imported)
			}
			if strings.HasPrefix(pkg.ImportPath, "laz/internal/common/") && (isAgentPackage(imported) || imported == "laz/internal/server" || strings.HasPrefix(imported, "laz/internal/server/")) {
				t.Errorf("common package %s imports application package %s", pkg.ImportPath, imported)
			}

			if isAgentPackage(pkg.ImportPath) && (imported == "laz/internal/server" || strings.HasPrefix(imported, "laz/internal/server/")) {
				t.Fatalf("agent package %s imports server package %s", pkg.ImportPath, imported)
			}
			if strings.HasPrefix(pkg.ImportPath, "laz/internal/server") && isAgentPackage(imported) {
				t.Fatalf("server package %s imports agent package %s", pkg.ImportPath, imported)
			}
		}
	}
}

func isAgentPackage(path string) bool {
	return strings.HasPrefix(path, "laz/internal/agent/")
}

func TestArtifactTransitiveDependencies(t *testing.T) {
	for _, tc := range []struct {
		name, command string
		forbidden     []string
	}{
		{name: "server", command: "laz/cmd/laz", forbidden: []string{"laz/internal/agent"}},
		{name: "hysteria-agent", command: "laz/cmd/lazgate-hysteria-agent", forbidden: []string{"laz/internal/server", "laz/internal/agent/amnezia", "laz/generated/nodeproto/amnezia"}},
		{name: "amnezia-agent", command: "laz/cmd/lazgate-amnezia-agent", forbidden: []string{"laz/internal/server", "laz/internal/agent/hysteria", "laz/generated/nodeproto/hysteria"}},
		{name: "masque-agent", command: "laz/cmd/lazgate-masque-agent", forbidden: []string{"laz/internal/server", "laz/internal/agent/hysteria", "laz/internal/agent/amnezia", "laz/generated/nodeproto/hysteria", "laz/generated/nodeproto/amnezia"}},
		{name: "installer", command: "laz/cmd/lazgate-installer", forbidden: []string{"laz/internal/server", "laz/internal/agent", "github.com/jackc/pgx"}},
		{name: "cascade-utils", command: "laz/cmd/lazgate-cascade-utils", forbidden: []string{"laz/internal/server", "laz/internal/agent", "github.com/jackc/pgx", "modernc.org/sqlite", "time/tzdata"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.forbidden = append(tc.forbidden, "laz/tools")
			if strings.HasSuffix(tc.name, "-agent") {
				tc.forbidden = append(tc.forbidden, "github.com/jackc/pgx", "time/tzdata", "laz/internal/installer")
			}
			out, err := exec.Command("go", "list", "-deps", "-f", "{{.ImportPath}}", tc.command).CombinedOutput()
			if err != nil {
				t.Fatalf("dependency resolution failed: %v\n%s", err, out)
			}
			for _, dependency := range strings.Fields(string(out)) {
				for _, forbidden := range tc.forbidden {
					if dependency == forbidden || strings.HasPrefix(dependency, forbidden+"/") {
						t.Errorf("%s transitively depends on forbidden package %s", tc.command, dependency)
					}
				}
			}
		})
	}
}
