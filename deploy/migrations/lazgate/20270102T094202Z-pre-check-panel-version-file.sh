# Older installations may have no marker or a stale installation tag.
# Check the path before replacing binaries. Confirmation writes the actual tag.
(
    set -eu
    root=/opt/lazgate
    for path in /opt "$root"; do
        test -d "$path" && test ! -L "$path" || exit 1
        test "$(stat -c %u "$path")" = 0
        test -z "$(find "$path" -maxdepth 0 -perm /022 -print)"
    done
    test ! -L "$root/version"
    if test -e "$root/version"; then
        test -f "$root/version"
        test "$(stat -c %u "$root/version")" = 0
    fi
)
