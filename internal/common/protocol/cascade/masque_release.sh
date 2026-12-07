# The caller supplies a private staging directory and the immutable release tag.
case "$(uname -m)" in x86_64) arch=x86_64;; aarch64|arm64) arch=aarch64;; *) exit 23;; esac
cd "$tmp"
name=laz-masque-server-$masque_release-linux-$arch
base=https://github.com/ro-gri/laz-masque-server/releases/download/$masque_release
curl --proto '=https' --proto-redir '=https' -fsSL --retry 3 --connect-timeout 15 --max-time 300 "$base/$name.tar.gz" -o "$name.tar.gz"
curl --proto '=https' --proto-redir '=https' -fsSL --retry 3 --connect-timeout 15 --max-time 60 "$base/$name.tar.gz.sha256" -o checksum
expected=$(awk 'NR==1 {print $1}' checksum)
printf '%s' "$expected" | grep -Eq '^[a-fA-F0-9]{64}$'
printf '%s  %s\n' "$expected" "$name.tar.gz" | sha256sum -c -
tar -xzf "$name.tar.gz" "$name/bin/laz-masque-server" "$name/bin/laz-masque-probe"
for binary in laz-masque-server laz-masque-probe; do
 test -f "$name/bin/$binary" && test ! -L "$name/bin/$binary" && test -x "$name/bin/$binary"
done
test "$("$name/bin/laz-masque-server" --version)" = "laz-masque-server ${masque_release#v}"
printf '%s\n' "$name" > archive-name
