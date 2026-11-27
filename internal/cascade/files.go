package cascade

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	contract "laz/internal/common/protocol/cascade"
	"os"
	"path/filepath"
	"regexp"
)

// Snapshot contains resolved CIDRs only, so apply never reads participant or country files.
type Snapshot struct {
	Version int           `json:"version"`
	IPv6    bool          `json:"outgoing_ipv6"`
	Sources []LinuxSource `json:"sources"`
	GeoIP   string        `json:"geoip,omitempty"`
}

var countryCode = regexp.MustCompile(`^[A-Z]{2}$`)

func Decode(data []byte, value any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(value); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("expected one JSON document")
	}
	return nil
}

func readFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() < 0 || info.Size() > 32<<20 {
		return nil, errors.New("cascade file must be regular and at most 32 MiB")
	}
	// Configurations and country files are published by rename. Allocate once,
	// and reject in-place changes rather than return a truncated document.
	data := make([]byte, int(info.Size()))
	if _, err := io.ReadFull(f, data); err != nil {
		return nil, err
	}
	var extra [1]byte
	if _, err := f.Read(extra[:]); err != io.EOF {
		return nil, errors.New("cascade file changed while reading")
	}
	return data, nil
}

func validSource(src LinuxSource) bool {
	for _, spec := range contract.Participants {
		if src.Name == spec.Name && src.Interface == spec.Interface && src.LocalUser == spec.User {
			return true
		}
	}
	return false
}

func (s Snapshot) Validate() error {
	if s.Version != SchemaVersion {
		return errors.New("unsupported cascade configuration version")
	}
	if s.GeoIP != "" && !geoFileName.MatchString(s.GeoIP) {
		return errors.New("invalid GeoIP snapshot name")
	}
	for _, src := range s.Sources {
		if !validSource(src) {
			return errors.New("invalid cascade participant")
		}
		for _, r := range src.Policy.Rules {
			if r.Kind != Network {
				return errors.New("compiled configuration must contain CIDRs, not countries or domains")
			}
		}
	}
	return validateRouting(s.Sources, nil)
}

func collect(root string, resolve func(string) ([]string, error)) (Snapshot, error) {
	s := Snapshot{Version: SchemaVersion, Sources: []LinuxSource{}}
	for _, spec := range contract.Participants {
		link := filepath.Join(root, spec.Link)
		info, err := os.Lstat(link)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return s, err
		}
		if info.Mode()&os.ModeSymlink == 0 {
			return s, fmt.Errorf("%s must be a symlink", link)
		}
		raw, err := readFile(link)
		if err != nil {
			return s, err
		}
		var p Participant
		if err = Decode(raw, &p); err != nil {
			return s, fmt.Errorf("%s: %w", link, err)
		}
		if p.Version != SchemaVersion || p.Source.Name != spec.Name || !validSource(p.Source) {
			return s, fmt.Errorf("invalid participant in %s", link)
		}
		if len(s.Sources) > 0 && s.IPv6 != p.IPv6 {
			return s, errors.New("participants disagree on shared tunnel IPv6")
		}
		s.IPv6 = p.IPv6
		for i, r := range p.Source.Policy.Rules {
			if r.Kind != Country {
				continue
			}
			if len(r.Values) == 0 {
				return s, errors.New("empty country rule")
			}
			networks := []string{}
			for _, code := range r.Values {
				if !countryCode.MatchString(code) {
					return s, errors.New("invalid country code")
				}
				prefixes, err := resolve(code)
				if err != nil {
					return s, err
				}
				networks = append(networks, prefixes...)
			}
			p.Source.Policy.Rules[i] = Rule{Kind: Network, Action: r.Action, Values: networks}
		}
		s.Sources = append(s.Sources, p.Source)
	}
	return s, s.Validate()
}

func loadSnapshot(path string) (Snapshot, []byte, error) {
	var snapshot Snapshot
	data, err := readFile(path)
	if err != nil {
		return snapshot, nil, err
	}
	if err = Decode(data, &snapshot); err != nil {
		return snapshot, nil, err
	}
	return snapshot, data, snapshot.Validate()
}
