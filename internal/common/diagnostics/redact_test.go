package diagnostics

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"log/slog"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestDiagnosticSecrets(t *testing.T) {
	for _, value := range []string{
		"password=canary", `{"password_hash":"canary"}`, "Authorization: Bearer canary", "Cookie: session=canary",
		`error="{\"password\":\"canary\"}"`,
		"PresharedKey = canary", "HeaderProtectionKey: canary", "PrivateKey=canary", "LAZ_SECRET_KEY=canary",
		"-----BEGIN OPENSSH PRIVATE KEY-----\ncanary\n-----END OPENSSH PRIVATE KEY-----",
		"failed https://user:canary@example.test/", "dial postgres://user:canary@db/app", "hy2://canary@example.test/",
		"https://example.test/register?invite_token=canary", "https://example.test/?%74oken=canary",
		"/sub/abcdefghijklmnopqrstuvwxyz1234567890", "--password canary", "Bearer canary",
		"https://client.example.test/0123456789012345678901234567890123456789012", "/s/1c3Abcd12345_-xy/all?overwrite=false", "/export/abcdefghijklmnopqrstuvwxyz1234567890", "https://example.test/export-group/abcdefghijklmnopqrstuvwxyz1234567890?profile=all",
		strings.Repeat("x", 9000) + "\npassword=canary",
	} {
		if got := Text(value); got != Redacted {
			t.Errorf("diagnostic not fully redacted for case %d", len(value))
		}
	}
	for _, value := range []string{"address already in use", "invalid password", "permission denied", "https://example.test/status", "operation failed at port 443"} {
		if Text(value) != value {
			t.Errorf("safe diagnostic lost: %q", value)
		}
	}
	if Text("failure a%2Bb", "a+b") != Redacted {
		t.Fatal("escaped known credential leaked")
	}
	value := Text(strings.Repeat("界", 3000))
	if !utf8.ValidString(value) || Text(value) != value {
		t.Fatal("invalid or non-idempotent truncation")
	}
}

func TestDiagnosticJSON(t *testing.T) {
	input := `{"step":"apply","count":9007199254740993,"items":[{"ssh_password":"canary","error":"token=canary","credentials":{"data":"canary"}}],"token_id":"00000000-0000-4000-8000-000000000001"}`
	got := JSON(input)
	if !json.Valid([]byte(got)) || strings.Contains(got, "canary") || !strings.Contains(got, "9007199254740993") || !strings.Contains(got, "00000000-0000-4000-8000-000000000001") {
		t.Fatal("unsafe JSON or metadata lost")
	}
	if JSON(got) != got {
		t.Fatal("JSON sanitation not idempotent")
	}
	if strings.Contains(JSON(`{"password":"canary"`), "canary") {
		t.Fatal("invalid JSON exposed")
	}
}

func TestDiagnosticLogging(t *testing.T) {
	var output bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&output, &slog.HandlerOptions{ReplaceAttr: LogAttr}))
	logger.With("operation_id", "operation-1").Error("failed", "error", errors.New("password=canary"), "token", "canary", "raw", []byte("canary"))
	logger.WithGroup("credentials").With("data", "canary").Info("test")
	log.New(LogWriter{Output: &output}, "", 0).Printf("failed: Authorization: canary")
	if strings.Contains(output.String(), "canary") || !strings.Contains(output.String(), "operation-1") {
		t.Fatal("logs exposed secret or lost safe identity")
	}
}

func TestDiagnosticArguments(t *testing.T) {
	args := Arguments([]string{"command", "--obfs-password", "canary", "--port", "443", "token=canary"})
	if strings.Contains(strings.Join(args, " "), "canary") || args[4] != "443" {
		t.Fatal("unsafe arguments or safe port lost")
	}
}
