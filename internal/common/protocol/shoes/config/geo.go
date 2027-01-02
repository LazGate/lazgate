package config

import (
	"encoding/hex"
	"errors"
	"laz/internal/common/protocol/cascade"
	"strings"
)

// Use the same distribution as the other cascade adapters. The active
// configuration always pins an immutable file, including during rollback.
const GeoScript = `set -eu
umask 077
dir=/etc/shoes
test -d "$dir" && test ! -L "$dir"
cd "$dir"
base=https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geoip.dat
tmp=$(mktemp -d .geo.XXXXXX)
trap 'rm -rf "$tmp"' EXIT
fetch() { curl --max-time 40 --proto '=https' --proto-redir '=https' --max-filesize 33554432 -fsSL "$1" -o "$2"; }
fetch "$base.sha256sum" "$tmp/checksum"
hash=$(awk 'NF==2 && $2=="geoip.dat" { print $1; n++ } END { if(n!=1)exit 1 }' "$tmp/checksum")
case "$hash" in *[!0-9a-f]*|'') exit 1;; esac
test "${#hash}" = 64
file="geoip-$hash.dat"
test ! -L "$file"
if ! test -f "$file"; then
 fetch "$base" "$tmp/geoip.dat"
 (cd "$tmp" && printf '%s  geoip.dat\n' "$hash" | sha256sum --status -c -)
 chown root:shoes "$tmp/geoip.dat"
 chmod 640 "$tmp/geoip.dat"
 mv "$tmp/geoip.dat" "$file"
fi
printf '%s  %s\n' "$hash" "$file" | sha256sum --status -c -
printf '%s\n' "$hash"
`

func (s Settings) RequiresGeo() bool {
	if len(s.BlockedCountries) != 0 {
		return true
	}
	if s.Tunnel != nil {
		for _, rule := range s.Tunnel.Policy.Rules {
			if rule.Kind == cascade.Country {
				return true
			}
		}
	}
	return false
}
func (s *Settings) PinGeo(hash string) error {
	hash = strings.TrimSpace(hash)
	if b, err := hex.DecodeString(hash); err != nil || len(b) != 32 || strings.ToLower(hash) != hash {
		return errors.New("invalid GeoIP digest")
	}
	s.geoFile = "/etc/shoes/geoip-" + hash + ".dat"
	return nil
}
