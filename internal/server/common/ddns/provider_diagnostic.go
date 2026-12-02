package ddns

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

func isProviderStatus(err error, statuses ...int) bool {
	var e *ProviderError
	if !errors.As(err, &e) {
		return false
	}
	for _, status := range statuses {
		if e.Status == status {
			return true
		}
	}
	return false
}

var diagnosticCredentials = regexp.MustCompile(`(?i)(?:authorization|bearer|token|password|secret|api[_-]?key)\s*[=:]?\s*(?:(?:bearer|token|basic)\s+)?(?:"[^"]*"|'[^']*'|[^\s,;]+)`)
var diagnosticURL = regexp.MustCompile(`(?i)https?://[^\s<>"']+`)

// Only these diagnostic fields may leave the HTTP boundary. Arbitrary fields
// (including record contents and request echoes) are never serialized to logs.
var diagnosticFields = []string{"code", "detail", "error", "errors", "message", "non_field_errors", "ttl"}

func providerDiagnostic(reader io.Reader, token Token, request any) string {
	const maxBody = 16 << 10
	raw, err := io.ReadAll(io.LimitReader(reader, maxBody+1))
	if err != nil || len(raw) > maxBody {
		return ""
	}
	var body any
	if json.Unmarshal(raw, &body) != nil {
		return ""
	}
	secrets := []string{string(token)}
	// Also suppress credentials returned in ignored fields, or echoed from a
	// request. Redact before truncating so a long credential cannot leak a prefix.
	var collect func(any, bool)
	collect = func(v any, sensitive bool) {
		switch v := v.(type) {
		case map[string]any:
			for k, x := range v {
				k = strings.ToLower(k)
				collect(x, sensitive || strings.Contains(k, "token") || strings.Contains(k, "secret") || strings.Contains(k, "password") || strings.Contains(k, "authorization") || strings.Contains(k, "key"))
			}
		case []any:
			for _, x := range v {
				collect(x, sensitive)
			}
		case string:
			if sensitive && v != "" {
				secrets = append(secrets, v)
			}
		}
	}
	collect(body, false)
	if raw, err := json.Marshal(request); err == nil {
		var v any
		if json.Unmarshal(raw, &v) == nil {
			collect(v, false)
		}
	}
	variants := []string{}
	for _, s := range secrets {
		if s != "" {
			variants = append(variants, s, url.QueryEscape(s), url.PathEscape(s), base64.StdEncoding.EncodeToString([]byte(s)))
		}
	}
	sort.Slice(variants, func(i, j int) bool { return len(variants[i]) > len(variants[j]) })
	clean := func(s string) string {
		for _, secret := range variants {
			s = strings.ReplaceAll(s, secret, "[redacted]")
		}
		if strings.Contains(s, "-----BEGIN") {
			return "[redacted]"
		}
		s = diagnosticURL.ReplaceAllString(s, "[URL redacted]")
		s = diagnosticCredentials.ReplaceAllString(s, "[redacted]")
		s = strings.Map(func(r rune) rune {
			if unicode.IsControl(r) || unicode.In(r, unicode.Cf) {
				return ' '
			}
			return r
		}, s)
		s = strings.Join(strings.Fields(s), " ")
		r := []rune(s)
		if len(r) > 512 {
			s = string(r[:512]) + "…"
		}
		return s
	}
	parts := []string{}
	var extract func(any, string, int)
	extract = func(v any, label string, depth int) {
		if depth > 5 || len(parts) >= 8 {
			return
		}
		switch v := v.(type) {
		case map[string]any:
			for _, k := range diagnosticFields {
				if x, ok := v[k]; ok {
					extract(x, k, depth+1)
				}
			}
		case []any:
			for _, x := range v {
				extract(x, label, depth+1)
			}
		case string:
			if label != "" {
				if s := clean(v); s != "" {
					parts = append(parts, label+": "+s)
				}
			}
		case float64:
			if label == "code" {
				b, _ := json.Marshal(v)
				parts = append(parts, "code: "+string(b))
			}
		}
	}
	extract(body, "", 0)
	result := []rune(strings.Join(parts, "; "))
	if len(result) > 2048 {
		result = append(result[:2048], '…')
	}
	return string(result)
}
