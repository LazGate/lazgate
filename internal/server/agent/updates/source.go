package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var errTemporarySource = errors.New("release source temporarily unavailable")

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

// AgentBase follows the running panel after a native self-update. The
// installer records its own tag in .env, which survives binary replacement.
// Preserve custom flat artifact directories and unversioned endpoints.
func (s Source) AgentBase(panelVersion string) string {
	base := strings.TrimRight(s.Base, "/")
	_, tag, found := strings.Cut(base, "/download/")
	if !found || !strings.HasPrefix(tag, "v") {
		return s.Base
	}
	if _, err := Version(tag); err != nil {
		return s.Base
	}
	if selected, err := s.URL(panelVersion); err == nil {
		return selected
	}
	return s.Base
}

func (s Source) URL(version string) (string, error) {
	v, e := Version(version)
	if e != nil {
		return "", e
	}
	base, e := s.trustedBase()
	if e != nil {
		return "", e
	}
	return base + "/download/" + v, nil
}
func (s Source) trustedBase() (string, error) {
	base := s.base()
	u, e := url.Parse(base)
	if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("trusted HTTPS release base is required")
	}
	return base, nil
}
func sourceReadError(err error) error {
	cause := err
	var requestErr *url.Error
	if errors.As(err, &requestErr) {
		cause = requestErr.Err
	}
	var networkErr net.Error
	if errors.As(cause, &networkErr) || errors.Is(cause, io.ErrUnexpectedEOF) || errors.Is(cause, io.EOF) {
		return fmt.Errorf("%w: %w", errTemporarySource, err)
	}
	return err
}
func (s Source) get(ctx context.Context, address string) ([]byte, error) {
	r, e := http.NewRequestWithContext(ctx, "GET", address, nil)
	if e != nil {
		return nil, e
	}
	resp, e := s.client().Do(r)
	if e != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// A non-nil response indicates that the redirect policy rejected the request.
		if resp != nil {
			return nil, e
		}
		return nil, sourceReadError(e)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		err := fmt.Errorf("release source returned HTTP %d", resp.StatusCode)
		if resp.StatusCode == http.StatusRequestTimeout || resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			return nil, fmt.Errorf("%w: %w", errTemporarySource, err)
		}
		return nil, err
	}
	raw, e := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024+1))
	if len(raw) > 4*1024*1024 {
		return nil, errors.New("release description exceeds limit")
	}
	if e != nil {
		return nil, sourceReadError(e)
	}
	return raw, nil
}

// Older panels request release.json and reject any new component.
func manifestName(version string) string {
	if n, err := Compare(version, "0.1.19"); err == nil && n > 0 {
		return "release-v2.json"
	}
	return "release.json"
}

func (s Source) Release(ctx context.Context, version string) (Release, error) {
	base, e := s.URL(version)
	if e != nil {
		return Release{}, e
	}
	raw, e := s.get(ctx, base+"/"+manifestName(version))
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
	base, err := s.trustedBase()
	if err != nil {
		return nil, err
	}
	if base != OfficialBase {
		raw, err := s.get(ctx, base+"/index.json")
		if err != nil {
			return nil, err
		}
		var tags []string
		err = json.Unmarshal(raw, &tags)
		if err == nil && tags == nil {
			return nil, errors.New("release index must be an array")
		}
		return tags, err
	}
	const pageSize = 30
	out := []string{}
	for page := 1; ; page++ {
		endpoint := fmt.Sprintf("https://api.github.com/repos/ro-gri/lazgate/releases?per_page=%d&page=%d", pageSize, page)
		raw, err := s.get(ctx, endpoint)
		if err != nil {
			return nil, err
		}
		var list []struct {
			Tag    string `json:"tag_name"`
			Draft  bool   `json:"draft"`
			Assets []struct {
				Name string `json:"name"`
			} `json:"assets"`
		}
		if err = json.Unmarshal(raw, &list); err != nil {
			return nil, err
		}
		if list == nil {
			return nil, errors.New("release index must be an array")
		}
		for _, r := range list {
			if _, err := Version(r.Tag); r.Draft || err != nil {
				continue
			}
			for _, a := range r.Assets {
				if a.Name == manifestName(r.Tag) {
					out = append(out, r.Tag)
					break
				}
			}
		}
		if len(list) < pageSize {
			return out, nil
		}
	}
}
