// Package diagnostics protects human-readable diagnostic sinks, not protocol data.
package diagnostics

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"
)

const Redacted = "<redacted>"

var secretAssignment = regexp.MustCompile(`(?i)(?:password|passwd|pass[_ -]?hash|password[_ -]?hash|private[_ -]?key|preshared[_ -]?key|pre-shared key|psk|header[_ -]?protection[_ -]?key|(?:secret|encryption|ssh)[_ -]?key|secret|token|authorization|cookie|api[_ -]?key|invite[_ -]?code)["']?\s*[:=]\s*\S`)
var secretArgument = regexp.MustCompile(`(?i)--(?:password|passwd|token|secret|private-key|preshared-key|api-key)\s+\S|\bBearer\s+\S`)
var urls = regexp.MustCompile(`(?i)(?:https?|postgres(?:ql)?|hy2|hysteria2|vpn)://[^\s<>"']+`)
var tokenPath = regexp.MustCompile(`(?i)/(?:(?:client|sub|c|hp|export|export-group)/[a-z0-9_-]{20,}|s/[a-z0-9_-]{16,}|[a-z0-9_-]{43}(?:[/?#\s]|$))`)

// Text deliberately suppresses the whole diagnostic when it contains labelled
// credentials. This handles multiline/JSON dumps without leaking adjacent values.
// Unlabelled secrets must also be supplied by the caller when known.
func redactText(value string, secrets ...string) string {
	if value == "" {
		return value
	}
	for _, secret := range secrets {
		if secret != "" && (strings.Contains(value, secret) || strings.Contains(value, url.QueryEscape(secret)) || strings.Contains(value, url.PathEscape(secret))) {
			return Redacted
		}
	}
	inspection := strings.NewReplacer(`\"`, `"`, `\'`, `'`).Replace(value)
	upper := strings.ToUpper(inspection)
	if (strings.Contains(upper, "-----BEGIN") && strings.Contains(upper, "PRIVATE KEY")) || secretAssignment.MatchString(inspection) || secretArgument.MatchString(inspection) || tokenPath.MatchString(inspection) {
		return Redacted
	}
	for _, raw := range urls.FindAllString(value, -1) {
		u, err := url.Parse(raw)
		if err != nil {
			return Redacted
		}
		if u.User != nil || u.Scheme == "hy2" || u.Scheme == "hysteria2" || u.Scheme == "vpn" {
			return Redacted
		}
		for key := range u.Query() {
			if sensitiveKey(key) {
				return Redacted
			}
		}
	}
	return strings.ReplaceAll(value, "\x00", "\uFFFD")
}

// FullOutput applies credential filtering without the GUI preview size limit.
func FullOutput(value string, secrets ...string) string { return redactText(value, secrets...) }

func Text(value string, secrets ...string) string {
	value = redactText(value, secrets...)
	if len(value) > 8000 {
		if strings.HasSuffix(value, "...<truncated>") && len(strings.TrimSuffix(value, "...<truncated>")) <= 8000 {
			return value
		}
		end := 8000
		for end > 0 && !utf8.RuneStart(value[end]) {
			end--
		}
		return value[:end] + "...<truncated>"
	}
	return value
}

// Output preserves the first and last 6 kB of action diagnostics. Redact before
// slicing so credentials crossing a retention boundary cannot escape filtering.
func Output(value string, secrets ...string) string {
	value = redactText(value, secrets...)
	const limit = 6000
	const omitted = "\n...<middle omitted>...\n"
	if len(value) <= 2*limit || (len(value) <= 2*limit+len(omitted) && strings.Contains(value, omitted)) {
		return value
	}
	end, start := limit, len(value)-limit
	for end > 0 && !utf8.RuneStart(value[end]) {
		end--
	}
	for start < len(value) && !utf8.RuneStart(value[start]) {
		start++
	}
	return value[:end] + omitted + value[start:]
}

func Arguments(values []string) []string {
	clean := make([]string, len(values))
	for i, value := range values {
		if i > 0 && sensitiveKey(strings.TrimLeft(values[i-1], "-")) {
			clean[i] = Redacted
		} else {
			clean[i] = Text(value)
		}
	}
	return clean
}

func sensitiveKey(key string) bool {
	key = strings.ToLower(strings.NewReplacer("_", "", "-", "", " ", "").Replace(key))
	key = strings.TrimSuffix(key, "pem")
	for _, suffix := range []string{"password", "passwd", "passwordhash", "passhash", "privatekey", "presharedkey", "headerprotectionkey", "secretkey", "encryptionkey", "sshkey", "credentials", "secret", "token", "authorization", "cookie", "apikey", "invitecode", "psk"} {
		if strings.HasSuffix(key, suffix) {
			return true
		}
	}
	return false
}

// JSON is only for audit/event payloads. Never use it for encrypted command
// payloads, credentials, exports, or other data needed to execute operations.
func JSON(value string) string {
	if value == "" {
		return value
	}
	var data any
	decoder := json.NewDecoder(strings.NewReader(value))
	decoder.UseNumber()
	if !json.Valid([]byte(value)) || decoder.Decode(&data) != nil {
		return `{"redacted":true}`
	}
	var clean func(any) any
	clean = func(v any) any {
		switch x := v.(type) {
		case map[string]any:
			for k, child := range x {
				if sensitiveKey(k) {
					x[k] = Redacted
				} else {
					x[k] = clean(child)
				}
			}
		case []any:
			for i := range x {
				x[i] = clean(x[i])
			}
		case string:
			return Text(x)
		}
		return v
	}
	encoded, err := json.Marshal(clean(data))
	if err != nil {
		return `{"redacted":true}`
	}
	return string(encoded)
}
