package cascade

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"
)

const GeoStateFile = "geoip-update.json"
const GeoStateDirectory = "/var/lib/lazgate-cascade"

type GeoStatus struct {
	Checked  time.Time `json:"checked"`
	Next     time.Time `json:"next"`
	Failures int       `json:"failures"`
	Error    string    `json:"error,omitempty"`
}

// ReadGeoStatus reads the persisted GeoIP update status and retry schedule.
func ReadGeoStatus(root string) (GeoStatus, error) {
	var state GeoStatus
	f, err := os.Open(filepath.Join(root, GeoStateFile))
	if err != nil {
		return state, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return state, err
	}
	if info.Size() > 64<<10 {
		return state, errors.New("GeoIP update state exceeds 64 KiB")
	}
	d := json.NewDecoder(io.LimitReader(f, 64<<10))
	d.DisallowUnknownFields()
	if err = d.Decode(&state); err != nil {
		return state, err
	}
	if d.Decode(new(any)) != io.EOF || state.Failures < 0 || state.Failures > 100 || state.Next.IsZero() {
		return state, errors.New("invalid GeoIP update state")
	}
	return state, nil
}
