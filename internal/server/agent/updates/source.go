package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const OfficialBase = "https://github.com/ro-gri/lazgate/releases"

type Source struct {
	Base   string
	Client *http.Client
}

func (s Source) client() *http.Client {
	if s.Client != nil {
		return s.Client
	}
	return &http.Client{Timeout: 60 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if r.URL.Scheme != "https" || len(via) > 10 {
			return errors.New("unsafe release redirect")
		}
		return nil
	}}
}
func (s Source) base() string {
	base := strings.TrimRight(s.Base, "/")
	if base == "" {
		return OfficialBase
	}
	if strings.HasSuffix(base, "/latest/download") {
		base = strings.TrimSuffix(base, "/latest/download")
	}
	if i := strings.Index(base, "/download/"); i >= 0 {
		base = base[:i]
	}
	return base
}
func (s Source) URL(version string) (string, error) {
	v, e := Version(version)
	if e != nil {
		return "", e
	}
	base := s.base()
	u, e := url.Parse(base)
	if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("trusted HTTPS release base is required")
	}
	return base + "/download/" + v, nil
}
func (s Source) get(ctx context.Context, address string) ([]byte, error) {
	r, e := http.NewRequestWithContext(ctx, "GET", address, nil)
	if e != nil {
		return nil, e
	}
	resp, e := s.client().Do(r)
	if e != nil {
		return nil, e
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("release source returned HTTP %d", resp.StatusCode)
	}
	raw, e := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024+1))
	if len(raw) > 4*1024*1024 {
		return nil, errors.New("release description exceeds limit")
	}
	return raw, e
}
func (s Source) Release(ctx context.Context, version string) (Release, error) {
	base, e := s.URL(version)
	if e != nil {
		return Release{}, e
	}
	raw, e := s.get(ctx, base+"/release.json")
	if e != nil {
		return Release{}, e
	}
	r, e := DecodeRelease(raw)
	if e != nil {
		return r, e
	}
	requested, _ := Version(version)
	actual, _ := Version(r.Version)
	if actual != requested {
		return r, errors.New("release identity mismatch")
	}
	return r, nil
}
func (s Source) Available(ctx context.Context) ([]string, error) {
	// Custom mirrors provide their own immutable release catalogue.
	endpoint := s.base() + "/index.json"
	if s.base() == OfficialBase {
		endpoint = "https://api.github.com/repos/ro-gri/lazgate/releases?per_page=30"
	}
	raw, e := s.get(ctx, endpoint)
	if e != nil {
		return nil, e
	}
	if s.base() != OfficialBase {
		var tags []string
		e = json.Unmarshal(raw, &tags)
		return tags, e
	}
	var list []struct {
		Tag    string `json:"tag_name"`
		Draft  bool   `json:"draft"`
		Assets []struct {
			Name string `json:"name"`
		} `json:"assets"`
	}
	if e = json.Unmarshal(raw, &list); e != nil {
		return nil, e
	}
	out := []string{}
	for _, r := range list {
		if r.Draft {
			continue
		}
		if _, e := Version(r.Tag); e != nil {
			continue
		}
		for _, a := range r.Assets {
			if a.Name == "release.json" {
				out = append(out, r.Tag)
				break
			}
		}
	}
	return out, nil
}
