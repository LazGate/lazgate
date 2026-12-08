package provisioning

import (
	"encoding/base64"
	"fmt"
	"laz/internal/common/util"
	"path/filepath"
)

// InitialFile publishes an installation-owned file without replacing an
// unexpected resource. Exact replay is a no-op; link provides no-clobber atomicity
// even if another writer creates the destination after the existence check.
// The caller runs as root and creates the parent directory first.
func InitialFile(path, content, mode, owner, group string) string {
	return fmt.Sprintf(`(
set -eu
umask 077
target=%s
parent=$(dirname "$target")
while :; do
 test ! -L "$parent" || { echo 'Installation parent is a symlink' >&2; exit 1; }
 test "$parent" != / || break
 parent=$(dirname "$parent")
done
test ! -L "$target" || { echo 'Installation target is a symlink' >&2; exit 1; }
staged=$(mktemp %s)
trap 'rm -f "$staged"' EXIT
printf '%%s' %s | base64 -d >"$staged"
chmod %s "$staged"
chown %s "$staged"
if test -e "$target"; then
 test "$(stat -c '%%a:%%U:%%G' "$target")" = %s || { echo 'Installation target has unexpected permissions' >&2; exit 1; }
 cmp -s "$staged" "$target" || { echo 'Installation target differs from saved content' >&2; exit 1; }
else
 ln "$staged" "$target" || { echo 'Installation target appeared during write' >&2; exit 1; }
fi
)
`, util.ShellQuote(path), util.ShellQuote(filepath.Join(filepath.Dir(path), ".lazgate-initial-XXXXXX")), util.ShellQuote(base64.StdEncoding.EncodeToString([]byte(content))), util.ShellQuote(mode), util.ShellQuote(owner+":"+group), util.ShellQuote(mode+":"+owner+":"+group))
}
