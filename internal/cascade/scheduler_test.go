package cascade

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"laz/generated/cascadegeo"
	contract "laz/internal/common/protocol/cascade"
)

func TestGeoScheduleUTC(t *testing.T) {
	for _, row := range []struct{ now, want string }{
		{"2026-11-27T23:00:00Z", "2026-11-28T02:00:00Z"},
		{"2026-11-28T01:59:59Z", "2026-11-28T02:00:00Z"},
		{"2026-11-28T02:00:00Z", "2026-12-05T02:00:00Z"},
		{"2026-12-31T12:00:00Z", "2027-01-02T02:00:00Z"},
		{"2026-11-28T04:59:59+03:00", "2026-11-28T02:00:00Z"},
		{"2026-11-27T22:00:00-04:00", "2026-12-05T02:00:00Z"},
	} {
		now, _ := time.Parse(time.RFC3339, row.now)
		if got := nextGeoUpdate(now).UTC().Format(time.RFC3339); got != row.want {
			t.Errorf("%s: %s != %s", row.now, got, row.want)
		}
		if nextGeoUpdate(now).Location() != time.UTC {
			t.Fatal("schedule must use UTC")
		}
	}
}

func TestGeoProviderDownload(t *testing.T) {
	if os.Getenv("LAZGATE_TEST_GEOIP_DOWNLOAD") != "1" {
		t.Skip("set LAZGATE_TEST_GEOIP_DOWNLOAD=1 for the live provider")
	}
	r, _ := fixture(t)
	r.GeoURL = ""
	r.Run = func(context.Context, string) error { return nil }
	if _, err := r.Update(context.Background()); err != nil {
		t.Fatal(err)
	}
	snapshot, _, err := loadSnapshot(filepath.Join(r.root(), "conf.json"))
	if err != nil || snapshot.GeoIP == "" || len(snapshot.Sources[0].Policy.Rules[0].Values) < 2 {
		t.Fatal(snapshot.GeoIP, err)
	}
	t.Logf("downloaded %s, NL networks: %d", snapshot.GeoIP, len(snapshot.Sources[0].Policy.Rules[0].Values))
}

func dueFixture(t *testing.T) (Runtime, time.Time) {
	t.Helper()
	r, _ := fixture(t)
	r.Run = func(context.Context, string) error { return nil }
	if _, err := r.Update(context.Background()); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 28, 2, 0, 0, 0, time.UTC)
	if err := r.saveGeoStatus(GeoStatus{Next: now}); err != nil {
		t.Fatal(err)
	}
	return r, now
}

func TestGeoRetrySurvivesRestartAndRecovers(t *testing.T) {
	r, now := dueFixture(t)
	var failed atomic.Bool
	failed.Store(true)
	var requests atomic.Int32
	raw := geoFixture(t, 193)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		requests.Add(1)
		if failed.Load() {
			w.WriteHeader(503)
			return
		}
		w.Write(raw)
	}))
	defer server.Close()
	r.GeoURL = server.URL
	before, _ := os.ReadFile(filepath.Join(r.root(), "conf.json"))
	next, err := r.Tick(context.Background(), now)
	if err == nil || !next.Equal(now.Add(time.Hour)) {
		t.Fatalf("first retry: %s %v", next, err)
	}
	state, err := contract.ReadGeoStatus(r.statusRoot())
	if err != nil || state.Failures != 1 || !strings.Contains(state.Error, "503") {
		t.Fatal(state, err)
	}
	after, _ := os.ReadFile(filepath.Join(r.root(), "conf.json"))
	if string(before) != string(after) {
		t.Fatal("failed update changed working state")
	}
	// New Runtime, no in-memory scheduler state.
	restarted := Runtime{Directory: r.root(), GeoURL: server.URL, Run: r.Run}
	if got, e := restarted.Tick(context.Background(), now.Add(30*time.Minute)); e != nil || !got.Equal(next) || requests.Load() != 1 {
		t.Fatal(got, e, requests.Load())
	}
	for attempt := 0; attempt < 15; attempt++ {
		at := next
		next, err = restarted.Tick(context.Background(), at)
		if err == nil || next.Sub(at) < time.Hour || next.Sub(at) > 24*time.Hour {
			t.Fatal(next.Sub(at), err)
		}
	}
	failed.Store(false)
	var applied int
	restarted.Run = func(context.Context, string) error { applied++; return nil }
	at := next
	next, err = restarted.Tick(context.Background(), at)
	if err != nil || !next.Equal(nextGeoUpdate(at)) || applied != 1 {
		t.Fatal(next, err, applied)
	}
	state, err = contract.ReadGeoStatus(r.statusRoot())
	if err != nil || state.Failures != 0 || state.Error != "" {
		t.Fatal(state, err)
	}
}

func TestGeoUnchangedAndKernelRollback(t *testing.T) {
	r, now := dueFixture(t)
	r.Run = func(context.Context, string) error { t.Fatal("unchanged rules reapplied"); return nil }
	if _, err := r.Tick(context.Background(), now); err != nil {
		t.Fatal(err)
	}
	// A different country changing must not cause kernel changes either.
	var list cascadegeo.GeoIPList
	proto.Unmarshal(geoFixture(t, 192), &list)
	list.Entry = append(list.Entry, &cascadegeo.GeoIP{CountryCode: "DE", Cidr: []*cascadegeo.CIDR{{Ip: []byte{198, 51, 100, 0}, Prefix: 24}}})
	raw, _ := proto.Marshal(&list)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(raw) }))
	defer server.Close()
	r.GeoURL = server.URL
	if err := r.saveGeoStatus(GeoStatus{Next: now}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Tick(context.Background(), now); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(filepath.Join(r.root(), "conf.json"))
	changed := geoFixture(t, 193)
	changedServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(changed) }))
	defer changedServer.Close()
	r.GeoURL = changedServer.URL
	var calls int
	r.Run = func(context.Context, string) error {
		calls++
		if calls == 1 {
			return errors.New("ipset test failure")
		}
		return nil
	}
	r.saveGeoStatus(GeoStatus{Next: now})
	if _, err := r.Tick(context.Background(), now); err == nil {
		t.Fatal("expected apply error")
	}
	after, _ := os.ReadFile(filepath.Join(r.root(), "conf.json"))
	if string(before) != string(after) || calls != 2 {
		t.Fatal("working database/configuration not restored", calls)
	}
}

func TestGeoMissingCountryAndUncommittedInput(t *testing.T) {
	r, now := dueFixture(t)
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests.Add(1); w.Write([]byte("invalid")) }))
	defer server.Close()
	r.GeoURL = server.URL
	r.Run = func(context.Context, string) error { t.Fatal("invalid data applied"); return nil }
	if _, err := r.Tick(context.Background(), now); err == nil {
		t.Fatal("corrupt database accepted")
	}
	var p Participant
	raw, _ := os.ReadFile(filepath.Join(r.root(), "participant.json"))
	Decode(raw, &p)
	p.Source.Policy.Default = Direct
	putJSON(t, filepath.Join(r.root(), "participant.json"), p)
	r.saveGeoStatus(GeoStatus{Next: now})
	if _, err := r.Tick(context.Background(), now); err == nil || !strings.Contains(err.Error(), "unfinished") {
		t.Fatal(err)
	}
	if requests.Load() != 1 {
		t.Fatal("downloaded while operation not committed")
	}
}

func TestGeoIPValidation(t *testing.T) {
	for _, entry := range []*cascadegeo.GeoIP{
		{CountryCode: "NL", ReverseMatch: true, Cidr: []*cascadegeo.CIDR{{Ip: []byte{192, 0, 2, 0}, Prefix: 24}}},
		{CountryCode: "NL", Cidr: []*cascadegeo.CIDR{{Ip: []byte{192, 0, 2, 0}, Prefix: 33}}},
		{CountryCode: "NL", Cidr: []*cascadegeo.CIDR{{Ip: []byte{192, 0, 2, 1}, Prefix: 24}}},
		{CountryCode: "NL"},
	} {
		raw, _ := proto.Marshal(&cascadegeo.GeoIPList{Entry: []*cascadegeo.GeoIP{entry}})
		if _, err := parseGeo(raw); err == nil {
			t.Fatal("invalid entry accepted", entry)
		}
	}
	db, err := parseGeo(geoFixture(t, 192))
	if err != nil {
		t.Fatal(err)
	}
	r, _ := fixture(t)
	delete(db.countries, "NL")
	if _, err := r.geoSnapshot(context.Background(), db); err == nil {
		t.Fatal("missing country accepted")
	}
}

func TestGeoMissedSchedule(t *testing.T) {
	r, _ := fixture(t)
	r.Run = func(context.Context, string) error { return nil }
	r.Update(context.Background())
	friday := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	if err := os.Chtimes(filepath.Join(r.root(), "conf.json"), friday, friday); err != nil {
		t.Fatal(err)
	}
	sunday := friday.Add(48 * time.Hour)
	next, err := r.Tick(context.Background(), sunday)
	if err != nil || !next.Equal(nextGeoUpdate(sunday)) {
		t.Fatal(next, err)
	}
	state, err := contract.ReadGeoStatus(r.statusRoot())
	if err != nil || !state.Checked.Equal(sunday) {
		t.Fatal(state, err)
	}
}
