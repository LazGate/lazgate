package cascade

import (
	"os"
	"testing"
)

func BenchmarkGeoDatabase(b *testing.B) {
	path := os.Getenv("LAZGATE_BENCH_GEOIP")
	if path == "" {
		b.Skip("set LAZGATE_BENCH_GEOIP to a geoip.dat file")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		b.Fatal(err)
	}
	b.SetBytes(int64(len(raw)))
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		db, err := parseGeo(raw)
		if err != nil {
			b.Fatal(err)
		}
		if len(db.countries) == 0 {
			b.Fatal("no countries")
		}
	}
}
