package cascade

import (
	"bytes"
	"net/netip"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"laz/generated/cascadegeo"
)

func compareGeoDecoder(t *testing.T, raw []byte) {
	t.Helper()
	db, err := parseGeo(raw)
	if err != nil {
		t.Fatal(err)
	}
	var reference cascadegeo.GeoIPList
	if err := proto.Unmarshal(raw, &reference); err != nil {
		t.Fatal(err)
	}
	if len(db.networks) != 0 {
		t.Fatal("eagerly expanded countries")
	}
	for _, entry := range reference.Entry {
		code := strings.ToUpper(entry.CountryCode)
		if !countryCode.MatchString(code) {
			continue
		}
		var want []string
		for _, cidr := range entry.Cidr {
			addr, ok := netip.AddrFromSlice(cidr.Ip)
			if !ok {
				t.Fatal("invalid reference IP")
			}
			want = append(want, netip.PrefixFrom(addr, int(cidr.Prefix)).String())
		}
		slices.Sort(want)
		want = slices.Compact(want)
		got, err := db.countryNetworks(code)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("country %s differs: %v", code, err)
		}
	}
}

func TestGeoWireMatchesProtobuf(t *testing.T) {
	raw := geoFixture(t, 192)
	raw = protowire.AppendTag(raw, 99, protowire.BytesType)
	raw = protowire.AppendString(raw, "unknown provider field")
	compareGeoDecoder(t, raw)
}

func TestGeoWireProviderMatchesProtobuf(t *testing.T) {
	path := os.Getenv("LAZGATE_BENCH_GEOIP")
	if path == "" {
		t.Skip("set LAZGATE_BENCH_GEOIP for the full provider database")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	compareGeoDecoder(t, raw)
}

func TestGeoWireRejectsMalformedData(t *testing.T) {
	valid := geoFixture(t, 192)
	for i := 0; i < len(valid); i++ {
		if _, err := parseGeo(valid[:i]); err == nil {
			t.Fatalf("accepted truncation at %d", i)
		}
	}
	for _, raw := range [][]byte{
		{0x08, 1}, // entry with wrong wire type
		{0x0a, 2, 0x0a, 0xff},
		{0x0a, 2, 0x08, 1},                   // country code with wrong wire type
		append(bytes.Clone(valid), valid...), // duplicate country
		append(bytes.Clone(valid), 0),        // invalid tag
	} {
		if _, err := parseGeo(raw); err == nil {
			t.Fatalf("accepted malformed database %x", raw)
		}
	}
}

func FuzzGeoWire(f *testing.F) {
	raw, _ := proto.Marshal(&cascadegeo.GeoIPList{Entry: []*cascadegeo.GeoIP{{CountryCode: "NL", Cidr: []*cascadegeo.CIDR{{Ip: []byte{192, 0, 2, 0}, Prefix: 24}}}}})
	f.Add(raw)
	f.Add([]byte{0xff})
	f.Fuzz(func(t *testing.T, raw []byte) {
		db, err := parseGeo(raw)
		if err != nil {
			return
		}
		for code := range db.countries {
			values, err := db.countryNetworks(code)
			if err != nil || len(values) == 0 {
				t.Fatalf("validated country cannot be read: %s, %v", code, err)
			}
			for _, value := range values {
				p, err := netip.ParsePrefix(value)
				if err != nil || p != p.Masked() || p.Bits() == 0 {
					t.Fatalf("invalid network %s", value)
				}
			}
		}
	})
}
