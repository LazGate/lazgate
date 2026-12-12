package provisioning

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"

	"laz/internal/common/diagnostics"
)

type diagnosticSecretsKey struct{}

// Collect the known secrets from the decrypted execution state before launching
// commands. They are used only in memory and never included in the journal.
func WithExecutionSecrets(ctx context.Context, payload []byte) context.Context {
	var value any
	if json.Unmarshal(payload, &value) != nil {
		return ctx
	}
	var secrets []string
	var visit func(any, string)
	visit = func(value any, key string) {
		switch v := value.(type) {
		case map[string]any:
			for k, item := range v {
				visit(item, k)
			}
		case []any:
			for _, item := range v {
				visit(item, key)
			}
		case string:
			normalized := strings.ToLower(strings.NewReplacer("_", "", "-", "").Replace(key))
			for _, part := range []string{"password", "privatekey", "presharedkey", "headerprotectionkey", "headerkey", "nodekeypem", "sshkey", "secret", "token"} {
				if strings.Contains(normalized, part) {
					if v != "" {
						secrets = append(secrets, v)
					}
					break
				}
			}
		}
	}
	visit(value, "")
	return context.WithValue(ctx, diagnosticSecretsKey{}, secrets)
}

// Unlabelled generated keys and base64-encoded configuration must not bypass the
// known-secret filter. Inspection happens over the complete bounded buffer, not
// individual network fragments. Overflow is never published as partial text.
var opaqueCredential = regexp.MustCompile(`[A-Za-z0-9+/_=-]{40,}`)

func executionText(ctx context.Context, value string) string {
	secrets, _ := ctx.Value(diagnosticSecretsKey{}).([]string)
	value = diagnostics.Text(value, secrets...)
	return opaqueCredential.ReplaceAllString(value, diagnostics.Redacted)
}

var diagnosticPrivateBlock = regexp.MustCompile(`(?s)-----BEGIN [^-]*PRIVATE KEY-----.*?(?:-----END [^-]*PRIVATE KEY-----|$)`)

// Keep independent diagnostic lines, while masking whole multiline key blocks
// before splitting. Wire fragments are assembled before this function is called.
func executionDiagnostics(ctx context.Context, value string) string {
	return diagnostics.Text(maskedExecutionLines(ctx, value))
}

func maskedExecutionLines(ctx context.Context, value string) string {
	value = diagnosticPrivateBlock.ReplaceAllString(value, "<redacted>")
	secrets, _ := ctx.Value(diagnosticSecretsKey{}).([]string)
	for _, secret := range secrets {
		if strings.ContainsAny(secret, "\r\n") {
			value = strings.ReplaceAll(value, secret, "<redacted>")
			for _, line := range strings.FieldsFunc(secret, func(r rune) bool { return r == '\n' || r == '\r' }) {
				value = strings.ReplaceAll(value, line, "<redacted>")
			}
		}
	}
	lines := strings.Split(value, "\n")
	for i, line := range lines {
		lines[i] = opaqueCredential.ReplaceAllString(diagnostics.FullOutput(line, secrets...), diagnostics.Redacted)
	}
	return strings.Join(lines, "\n")
}
