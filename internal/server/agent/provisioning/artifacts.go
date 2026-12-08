package provisioning

import (
	"laz/internal/common/util"
	"strings"
)

// ArtifactSources checks HTTPS availability without installing or downloading
// scripts. {arch} is the Go release architecture; {machine} is the Rust target.
func ArtifactSources(urls ...string) string {
	script := `set -eu
command -v curl >/dev/null
case "$(uname -m)" in x86_64|amd64) arch=amd64; machine=x86_64;; aarch64|arm64) arch=arm64; machine=aarch64;; *) exit 23;; esac
`
	for _, url := range urls {
		value := util.ShellQuote(url)
		value = strings.ReplaceAll(value, "{arch}", "'\"$arch\"'")
		value = strings.ReplaceAll(value, "{machine}", "'\"$machine\"'")
		script += "curl --proto '=https' --proto-redir '=https' -fsIL --connect-timeout 10 --max-time 25 " + value + " >/dev/null\n"
	}
	return script
}
