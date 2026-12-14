package cascade

import (
	"strings"

	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning/uninstall"
)

func installBinaryScript(base string) string {
	// Registration belongs only to the Linux routing host. Stage and verify
	// downloads first, then register before installing any persistent files.
	prepare := uninstall.PrepareScript(uninstall.Cascade)
	if strings.TrimSpace(base) == "" {
		return "test -x /usr/local/bin/lazgate-cascade-utils\n" + prepare
	}
	return `(
test ! -L /usr/local/bin/lazgate-cascade-utils
# Existing binaries belong to whole-host release updates, not routing edits.
if ! test -x /usr/local/bin/lazgate-cascade-utils; then
case "$(uname -m)" in
 x86_64) cascade_arch=amd64 ;;
 aarch64|arm64) cascade_arch=arm64 ;;
 *) echo 'Unsupported cascade architecture' >&2; exit 1 ;;
esac
cascade_asset="lazgate-cascade-utils-linux-$cascade_arch"
cascade_tmp=$(mktemp -d)
trap 'rm -rf "$cascade_tmp"' EXIT
` + "cascade_base=" + util.ShellQuote(strings.TrimRight(base, "/")) + `
curl --connect-timeout 15 --max-time 180 -fsSL "$cascade_base/$cascade_asset" -o "$cascade_tmp/$cascade_asset"
curl --connect-timeout 15 --max-time 60 -fsSL "$cascade_base/checksums.txt" -o "$cascade_tmp/checksums.txt"
awk -v asset="$cascade_asset" '$2 == asset {print; count++} END {if(count != 1) exit 1}' "$cascade_tmp/checksums.txt" > "$cascade_tmp/verify.txt"
(cd "$cascade_tmp" && sha256sum -c verify.txt)
curl --connect-timeout 15 --max-time 60 -fsSL "$cascade_base/release.json" -o "$cascade_tmp/release.json"
(cd "$cascade_tmp" && grep ' release.json$' checksums.txt | sha256sum -c -)
fi
` + prepare + `
if test -x /usr/local/bin/lazgate-cascade-utils; then exit 0; fi
install -d -m 700 /var/lib/lazgate/release-baselines
test ! -L /var/lib/lazgate/release-baselines/cascade.json
install -m 600 "$cascade_tmp/release.json" /var/lib/lazgate/release-baselines/cascade.json
install -m 755 "$cascade_tmp/$cascade_asset" /usr/local/bin/.lazgate-cascade-utils-new
mv -f /usr/local/bin/.lazgate-cascade-utils-new /usr/local/bin/lazgate-cascade-utils
rm -rf "$cascade_tmp"
trap - EXIT
)
`
}
