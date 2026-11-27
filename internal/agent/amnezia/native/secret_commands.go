package native

// Native commands receive key material through stdin and private tmpfs files.
const (
	pskTmpfsPrefix = "/dev/shm/lazgate-awg-psk-"
	keyTmpfsPrefix = "/dev/shm/lazgate-awg-key-"

	hostAWGScript = `
awg_binary=$1
use_sudo=$2
shift 2
awg() {
	if [ "$use_sudo" = true ]; then sudo -n "$awg_binary" "$@"; else command "$awg_binary" "$@"; fi
}
`
	pskStdinScript = hostAWGScript + `
if [ ! -d /dev/shm ] || [ ! -w /dev/shm ]; then
	echo "PSK tmpfs unavailable: /dev/shm must be a writable tmpfs mount on the host" >&2
	exit 1
fi
if ! awk '$5 == "/" || $5 == "/dev" || $5 == "/dev/shm" { split($0, fields, " - "); split(fields[2], fs); visible_fstype = fs[1] } END { exit visible_fstype != "tmpfs" }' /proc/self/mountinfo; then
	echo "PSK tmpfs unavailable: /dev/shm visible mount is not tmpfs; check /proc/self/mountinfo" >&2
	exit 1
fi
dir=$3
case "$dir" in
	/dev/shm/lazgate-awg-psk-[0-9a-f]*) ;;
	*)
		echo "PSK tmpfs unavailable: invalid temporary directory path" >&2
		exit 1
		;;
esac
if ! mkdir -m 700 "$dir"; then
	echo "PSK tmpfs unavailable: cannot create a temporary directory in /dev/shm" >&2
	exit 1
fi
cleanup() {
	if [ -n "${dir:-}" ]; then
		rm -rf "$dir"
		dir=
	fi
}
on_signal() {
	cleanup
	trap - EXIT
	exit 1
}
trap cleanup EXIT
trap on_signal HUP INT TERM
iface=$1
public_key=$2
shift 3
psk_path="$dir/psk"
umask 077
cat > "$psk_path"
awg set "$iface" peer "$public_key" "$@" preshared-key "$psk_path"
`
	interfaceConfigStdinScript = hostAWGScript + `
if [ ! -d /dev/shm ] || [ ! -w /dev/shm ]; then
	echo "private key tmpfs unavailable: /dev/shm must be a writable tmpfs mount on the host" >&2
	exit 1
fi
if ! awk '$5 == "/" || $5 == "/dev" || $5 == "/dev/shm" { split($0, fields, " - "); split(fields[2], fs); visible_fstype = fs[1] } END { exit visible_fstype != "tmpfs" }' /proc/self/mountinfo; then
	echo "private key tmpfs unavailable: /dev/shm visible mount is not tmpfs" >&2
	exit 1
fi
iface=$1
dir=$2
shift 2
case "$dir" in
	/dev/shm/lazgate-awg-key-[0-9a-f]*) ;;
	*) echo "invalid private key temporary directory" >&2; exit 1 ;;
esac
mkdir -m 700 "$dir"
cleanup() { rm -rf "$dir"; }
on_signal() { cleanup; trap - EXIT; exit 1; }
trap cleanup EXIT
trap on_signal HUP INT TERM
key_path="$dir/private-key"
umask 077
IFS= read -r private_key
IFS= read -r header_key
printf '%s\n' "$private_key" > "$key_path"
header_path="$dir/header-key"
printf '%s\n' "$header_key" > "$header_path"
awg set "$iface" private-key "$key_path" header-protection-key "$header_path" "$@"
`
)
