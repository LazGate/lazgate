package updates

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"laz/internal/common/digest"
	"laz/internal/common/util"
	"net"
	"net/http"
	"time"
)

const SocketPath = "/run/lazgate-updater/control.sock"

const MaxLocalRequestBytes = 2 << 20

type LocalRequest struct {
	MarkerBaseline digest.SHA256 `json:"marker_baseline,omitempty"`
	MarkerAction   string        `json:"marker_action,omitempty"`
	Attempt        util.UUID     `json:"attempt,omitempty"`
	Action         string        `json:"action"`
	Plan           *Plan         `json:"plan,omitempty"`
	ID             util.UUID     `json:"id"`
	Through        int64         `json:"through,omitempty"`
}

func LocalCall(ctx context.Context, action string, p *Plan, id util.UUID, through ...int64) (string, error) {
	request := LocalRequest{Action: action, Plan: p, ID: id}
	if len(through) > 0 {
		request.Through = through[0]
	}
	return localRequest(ctx, request)
}

func LocalResume(ctx context.Context, id, attempt util.UUID) (string, error) {
	return localRequest(ctx, LocalRequest{Action: "resume", ID: id, Attempt: attempt})
}

func (request LocalRequest) encode() ([]byte, error) {
	raw, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	if len(raw) > MaxLocalRequestBytes {
		return nil, errors.New("self-update request exceeds the local updater limit of 2 MiB")
	}
	return raw, nil
}
func localRequest(ctx context.Context, request LocalRequest) (string, error) {
	raw, err := request.encode()
	if err != nil {
		return "", err
	}
	client := &http.Client{Timeout: 10 * time.Minute, Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", SocketPath)
	}}}
	req, e := http.NewRequestWithContext(ctx, "POST", "http://localhost/control", bytes.NewReader(raw))
	if e != nil {
		return "", e
	}
	resp, e := client.Do(req)
	if e != nil {
		return "", e
	}
	return readLocalResponse(resp)
}

func readLocalResponse(resp *http.Response) (string, error) {
	defer resp.Body.Close()
	body, e := io.ReadAll(io.LimitReader(resp.Body, (4<<20)+1))
	if e != nil {
		return "", e
	}
	if len(body) > 4<<20 {
		return "", errors.New("updater response exceeds page limit")
	}
	if resp.StatusCode != 200 {
		return "", errors.New(string(body))
	}
	return string(body), nil
}

func LocalAttemptCall(ctx context.Context, id, attempt util.UUID, action string) (string, error) {
	return localRequest(ctx, LocalRequest{Action: action, ID: id, Attempt: attempt})
}

func LocalMarker(ctx context.Context, action string, id util.UUID) (string, error) {
	return localRequest(ctx, LocalRequest{Action: "operation-marker", MarkerAction: action, ID: id})
}

func LocalMarkerClaim(ctx context.Context, id util.UUID, baseline digest.SHA256) (string, error) {
	return localRequest(ctx, LocalRequest{Action: "operation-marker", MarkerAction: "claim", MarkerBaseline: baseline, ID: id})
}
