package native

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"laz/internal/agent/common/command"
	masqueconfig "laz/internal/common/protocol/masque/config"
	"laz/internal/common/util"
)

const maxStatsBytes = 32 << 20

var errAccountingUnavailable = errors.New("MASQUE accounting API unavailable")

type Options struct {
	StatsURL    string
	ServiceName string
	LogLines    int
	Runtime     *command.Runtime
	ConfigPath  string
	BinaryPath  string
	Integration masqueconfig.Integration
}
type Client struct {
	options Options
	http    *http.Client
	runtime *command.Runtime
	mu      sync.Mutex
}
type Traffic struct {
	ID util.UUID `json:"id"`
	RX uint64    `json:"rx_bytes"`
	TX uint64    `json:"tx_bytes"`
}

func (t *Traffic) UnmarshalJSON(raw []byte) error {
	var wire struct {
		ID util.UUID `json:"id"`
		RX *uint64   `json:"rx_bytes"`
		TX *uint64   `json:"tx_bytes"`
	}
	if json.Unmarshal(raw, &wire) != nil || wire.ID.IsZero() || wire.RX == nil || wire.TX == nil {
		return errors.New("invalid MASQUE traffic row")
	}
	*t = Traffic{ID: wire.ID, RX: *wire.RX, TX: *wire.TX}
	return nil
}

type Snapshot struct {
	InstanceID util.UUID   `json:"instance_id"`
	Traffic    []Traffic   `json:"traffic"`
	Online     []util.UUID `json:"online"`
}

func New(options Options) *Client {
	rt := options.Runtime
	if rt == nil {
		rt = command.New()
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	return &Client{options: options, runtime: rt, http: &http.Client{Timeout: 10 * time.Second, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}
func (c *Client) Close() { c.http.CloseIdleConnections() }

func (c *Client) Kick(ctx context.Context, id util.UUID) error {
	if id.IsZero() {
		return errors.New("MASQUE kick requires a connection UUID")
	}
	body, err := json.Marshal(struct {
		ID util.UUID `json:"id"`
	}{id})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.options.StatsURL, "/")+"/kickAuth", bytes.NewReader(body))
	if err != nil {
		return errors.New("invalid MASQUE accounting URL")
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return errors.New("MASQUE kick API unavailable")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("MASQUE kick API returned HTTP %d", res.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, 4097))
	var result struct {
		OK bool `json:"ok"`
	}
	if err != nil || len(raw) > 4096 || json.Unmarshal(raw, &result) != nil || !result.OK {
		return errors.New("invalid MASQUE kick acknowledgement")
	}
	return nil
}

// CollectStats waits for MASQUE readiness within the telemetry collection deadline.
func (c *Client) CollectStats(ctx context.Context) (Snapshot, error) {
	retry := time.NewTicker(250 * time.Millisecond)
	defer retry.Stop()
	for ctx.Err() == nil {
		ready, err := c.probeReadiness(ctx, readinessPath)
		if err != nil {
			return Snapshot{}, err
		}
		if ready {
			snapshot, err := c.Stats(ctx)
			if !errors.Is(err, errAccountingUnavailable) {
				return snapshot, err
			}
			// The separate accounting listener can still be coming up.
		}
		select {
		case <-ctx.Done():
		case <-retry.C:
		}
	}
	return Snapshot{}, fmt.Errorf("waiting for MASQUE accounting readiness: %w", ctx.Err())
}

// Stats reads one complete bounded snapshot. Never use clear/reset endpoints.
func (c *Client) Stats(ctx context.Context) (Snapshot, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(c.options.StatsURL, "/")+"/stats", nil)
	if err != nil {
		return Snapshot{}, errors.New("invalid MASQUE accounting URL")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return Snapshot{}, errAccountingUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return Snapshot{}, fmt.Errorf("MASQUE accounting API returned HTTP %d", res.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxStatsBytes+1))
	if err != nil || len(raw) > maxStatsBytes {
		return Snapshot{}, errors.New("incomplete or oversized MASQUE accounting response")
	}
	var snapshot Snapshot
	if json.Unmarshal(raw, &snapshot) != nil || snapshot.InstanceID.IsZero() || snapshot.Traffic == nil || snapshot.Online == nil {
		return Snapshot{}, errors.New("invalid MASQUE accounting response")
	}
	seen := make(map[util.UUID]bool, len(snapshot.Traffic))
	for _, r := range snapshot.Traffic {
		if r.ID.IsZero() || seen[r.ID] || r.RX > math.MaxInt64 || r.TX > math.MaxInt64 {
			return Snapshot{}, errors.New("invalid MASQUE traffic counters")
		}
		seen[r.ID] = true
	}
	seen = make(map[util.UUID]bool, len(snapshot.Online))
	for _, id := range snapshot.Online {
		if id.IsZero() || seen[id] {
			return Snapshot{}, errors.New("invalid MASQUE online identities")
		}
		seen[id] = true
	}
	return snapshot, nil
}

func (c *Client) Status(ctx context.Context) (string, error) {
	r, err := c.runtime.Run(ctx, []string{"systemctl", "show", c.options.ServiceName, "--property=ActiveState", "--value"}, nil)
	if err != nil {
		return "", err
	}
	status := strings.TrimSpace(r.Stdout)
	if status == "" {
		return "", errors.New("empty MASQUE service status")
	}
	return status, nil
}
func (c *Client) SetRunning(ctx context.Context, running bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	action := "stop"
	if running {
		action = "start"
	}
	_, err := c.runtime.Run(ctx, []string{"sudo", "-n", "systemctl", action, c.options.ServiceName}, nil)
	return err
}

func (c *Client) Restart(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.restart(ctx)
}
func (c *Client) restart(ctx context.Context) (string, error) {
	r, err := c.runtime.Run(ctx, []string{"sudo", "-n", "systemctl", "restart", c.options.ServiceName}, nil)
	if err != nil {
		return r.Stdout, err
	}
	status, err := c.Status(ctx)
	if err != nil {
		return "", err
	}
	if status != "active" {
		return "", errors.New("MASQUE service is not active after restart")
	}
	if _, err = c.Stats(ctx); err != nil {
		return "", err
	}
	return status, nil
}
func (c *Client) Logs(ctx context.Context) (string, error) {
	r, err := c.runtime.Run(ctx, []string{"sudo", "-n", "journalctl", "-u", c.options.ServiceName, "-n", strconv.Itoa(c.options.LogLines), "--no-pager"}, nil)
	return r.Stdout, err
}
