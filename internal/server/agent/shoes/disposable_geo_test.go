package shoes

import (
	"fmt"
	"testing"

	"google.golang.org/protobuf/proto"

	geo "laz/generated/cascadegeo"
	"laz/internal/common/digest"
)

// Synthetic country records use documentation addresses on the disposable
// host. The installer and agent still verify the HTTPS response and digest.
func testGeoFiles(t *testing.T, files map[string][]byte) {
	t.Helper()
	data, err := proto.Marshal(&geo.GeoIPList{Entry: []*geo.GeoIP{
		{CountryCode: "FI", Cidr: []*geo.CIDR{{Ip: []byte{192, 0, 2, 43}, Prefix: 32}}},
		{CountryCode: "SE", Cidr: []*geo.CIDR{{Ip: []byte{192, 0, 2, 44}, Prefix: 32}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	files["/geoip.dat"] = data
	files["/geoip.dat.sha256sum"] = []byte(fmt.Sprintf("%s  geoip.dat\n", digest.Sum256(data)))
}

const testGeoTransport = `
test -f /run/shoes-disposable-fixture
test ! -e /usr/local/bin/curl
ip addr add 192.0.2.43/32 dev lo
ip addr add 192.0.2.44/32 dev lo
printf '192.0.2.43 geo.example.org\n192.0.2.44 geo2.example.org\n' >>/etc/hosts
cat >/usr/local/bin/curl <<'SH'
#!/bin/bash
set -eu
source=$(cat /run/test-geo-url)
args=()
for arg in "$@"; do
 case "$arg" in
  https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geoip.dat|https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geoip.dat.sha256sum)
     arg="$source/${arg##*/}";;
 esac
 args+=("$arg")
done
exec /usr/bin/curl "${args[@]}"
SH
chmod 755 /usr/local/bin/curl
touch /run/test-geo
`
