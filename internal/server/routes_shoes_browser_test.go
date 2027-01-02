package server

import (
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
	"time"
)

// Opt-in browser verification against real Go-rendered HTML and production assets.
// API fixtures are supplied by Playwright; no running installation is modified.
func TestShoesBrowser(t *testing.T) {
	outputDir := os.Getenv("LAZ_SHOES_SCREENSHOTS")
	if outputDir == "" {
		t.Skip("set LAZ_SHOES_SCREENSHOTS to an output directory")
	}
	module := os.Getenv("LAZ_CSP_PLAYWRIGHT")
	if module == "" {
		t.Skip("set LAZ_CSP_PLAYWRIGHT to the installed playwright/index.mjs path")
	}
	srv := newTestServer(t, Config{WebPrefix: "/admin"}, nil)
	server := httptest.NewServer(srv.Routes())
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "common/front/tests/shoes.browser.mjs", server.URL, module, outputDir)
	output, err := cmd.CombinedOutput()
	t.Log(string(output))
	if err != nil {
		t.Fatal(err)
	}
}
