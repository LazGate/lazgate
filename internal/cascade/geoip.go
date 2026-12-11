package cascade

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"laz/internal/common/atomicfile"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

const GeoIPURL = "https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geoip.dat"
const maxGeoSize = 32 << 20

var geoFileName = regexp.MustCompile(`^[0-9a-f]{64}\.dat$`)

type geoDatabase struct {
	raw       []byte
	name      string
	countries map[string][]byte
	networks  map[string][]string
}

func parseGeo(data []byte) (*geoDatabase, error) {
	if len(data) == 0 || len(data) > maxGeoSize {
		return nil, errors.New("invalid GeoIP database size")
	}
	db := &geoDatabase{raw: data, name: fmt.Sprintf("%x.dat", sha256.Sum256(data)), countries: map[string][]byte{}, networks: map[string][]string{}}
	if err := db.indexCountries(); err != nil {
		return nil, fmt.Errorf("decode GeoIP database: %w", err)
	}
	if len(db.countries) == 0 {
		return nil, errors.New("GeoIP database contains no countries")
	}
	return db, nil
}

func (r Runtime) downloadGeo(ctx context.Context) (*geoDatabase, error) {
	url := r.GeoURL
	if url == "" {
		url = GeoIPURL
	}
	client := r.HTTP
	if client == nil {
		client = &http.Client{Timeout: 2 * time.Minute}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download GeoIP: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download GeoIP: HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxGeoSize+1))
	if err != nil {
		return nil, fmt.Errorf("read GeoIP: %w", err)
	}
	return parseGeo(raw)
}

// Country data is immutable; the active snapshot is the atomic commit pointer.
// A failed apply cannot replace the database used by the working configuration.
func (r Runtime) geoSnapshot(ctx context.Context, db *geoDatabase) (Snapshot, error) {
	used := false
	snapshot, err := collect(r.root(), func(code string) ([]string, error) {
		used = true
		if db == nil {
			current, _, err := loadSnapshot(filepath.Join(r.root(), "conf.json"))
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, err
			}
			if current.GeoIP != "" {
				raw, err := readFile(filepath.Join(r.root(), "countries", current.GeoIP))
				if err != nil {
					return nil, err
				}
				db, err = parseGeo(raw)
				if err != nil {
					return nil, err
				}
				if db.name != current.GeoIP {
					return nil, errors.New("GeoIP snapshot checksum mismatch")
				}
			} else {
				db, err = r.downloadGeo(ctx)
				if err != nil {
					return nil, err
				}
			}
		}
		return db.countryNetworks(code)
	})
	if err != nil {
		return snapshot, err
	}
	if used {
		dir := filepath.Join(r.root(), "countries")
		if err := os.MkdirAll(dir, 0700); err != nil {
			return snapshot, err
		}
		path := filepath.Join(dir, db.name)
		old, readErr := readFile(path)
		if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
			return snapshot, readErr
		}
		if !bytes.Equal(old, db.raw) {
			if err := atomicfile.WritePrivate(path, db.raw); err != nil {
				return snapshot, err
			}
		}
		snapshot.GeoIP = db.name
	}
	return snapshot, nil
}
