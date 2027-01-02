// Package native implements Shoes' three local management methods.
package native

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"
	"unicode/utf8"

	"laz/internal/common/util"
)

const (
	maxKickIDs   = 1024
	maxKickBytes = 64 << 10
)

var ErrNotReady = errors.New("Shoes not ready")
var ErrInvalidSnapshot = errors.New("invalid Shoes statistics snapshot")

type Client struct{ http *http.Client }

func New(socket string) *Client {
	d := &net.Dialer{}
	tr := &http.Transport{DisableCompression: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return d.DialContext(ctx, "unix", socket)
	}}
	return &Client{http: &http.Client{Transport: tr, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}
func (c *Client) Close() { c.http.CloseIdleConnections() }

func (c *Client) call(ctx context.Context, path string, body []byte, expected int) ([]byte, error) {
	method := http.MethodGet
	if body != nil {
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://localhost"+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if path == "/health" && res.StatusCode == http.StatusServiceUnavailable {
		return nil, ErrNotReady
	}
	if res.StatusCode != expected {
		return nil, fmt.Errorf("Shoes %s returned HTTP %d", path, res.StatusCode)
	}
	return io.ReadAll(res.Body)
}

func (c *Client) Health(ctx context.Context) error {
	_, err := c.call(ctx, "/health", nil, http.StatusOK)
	return err
}

func (c *Client) Kick(ctx context.Context, ids []util.UUID) error {
	for _, id := range ids {
		if id.IsZero() {
			return errors.New("invalid Shoes kick ID")
		}
	}
	var failures []error
	for len(ids) > 0 {
		n := min(len(ids), maxKickIDs)
		raw, err := json.Marshal(struct {
			IDs []util.UUID `json:"ids"`
		}{ids[:n]})
		if err != nil || len(raw) > maxKickBytes {
			return errors.New("invalid Shoes kick request")
		}
		if _, err = c.call(ctx, "/kick", raw, http.StatusNoContent); err != nil {
			failures = append(failures, err)
		}
		if ctx.Err() != nil {
			break
		}
		ids = ids[n:]
	}
	return errors.Join(failures...)
}

type User struct {
	ID          util.UUID `json:"id"`
	RX          int64     `json:"rx"`
	TX          int64     `json:"tx"`
	Connections int32     `json:"connections"`
}

func (u *User) UnmarshalJSON(data []byte) error {
	var row struct {
		ID          util.UUID `json:"id"`
		RX          *int64    `json:"rx"`
		TX          *int64    `json:"tx"`
		Connections *int32    `json:"connections"`
	}
	if json.Unmarshal(data, &row) != nil || row.ID.IsZero() || row.RX == nil || row.TX == nil || row.Connections == nil || *row.RX < 0 || *row.TX < 0 || *row.Connections < 0 {
		return ErrInvalidSnapshot
	}
	*u = User{row.ID, *row.RX, *row.TX, *row.Connections}
	return nil
}

type Snapshot struct {
	InstanceID           util.UUID
	CertificateExpiresAt *int64
	Users                []User
}

func (c *Client) Stats(ctx context.Context) (Snapshot, error) {
	data, err := c.call(ctx, "/stats", nil, http.StatusOK)
	if err != nil {
		return Snapshot{}, err
	}
	return decodeSnapshot(data)
}

func decodeSnapshot(data []byte) (Snapshot, error) {
	var wire struct {
		InstanceID util.UUID       `json:"instance_id"`
		Expiry     json.RawMessage `json:"certificate_expires_at"`
		Users      []User          `json:"users"`
	}
	var expiry *int64
	if !utf8.Valid(data) || json.Unmarshal(data, &wire) != nil || wire.InstanceID.IsZero() || wire.Users == nil || json.Unmarshal(wire.Expiry, &expiry) != nil {
		return Snapshot{}, ErrInvalidSnapshot
	}
	// X.509 times are bounded by year 9999.
	if expiry != nil && (*expiry < 0 || *expiry > 253402300799) {
		return Snapshot{}, ErrInvalidSnapshot
	}
	seen := make(map[util.UUID]struct{}, len(wire.Users))
	for _, u := range wire.Users {
		if _, ok := seen[u.ID]; ok {
			return Snapshot{}, ErrInvalidSnapshot
		}
		seen[u.ID] = struct{}{}
	}
	return Snapshot{wire.InstanceID, expiry, wire.Users}, nil
}
