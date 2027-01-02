package shoes

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	commonpb "laz/generated/nodeproto/agentcommon"
	pb "laz/generated/nodeproto/shoes"
	agentcommon "laz/internal/agent/common"
	"laz/internal/agent/common/command"
	"laz/internal/agent/common/configfile"
	"laz/internal/agent/shoes/config"
	"laz/internal/agent/shoes/native"
	"laz/internal/common/protocol"
	settings "laz/internal/common/protocol/shoes/config"
)

type service struct {
	cfg    config.Config
	client *native.Client
	rt     *command.Runtime
	mu     sync.Mutex
}

func (s *service) run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if name == "sudo" {
		args = append([]string{"-n"}, args...)
	}
	r, err := s.rt.RunSecretOutput(ctx, append([]string{name}, args...))
	return []byte(r.Stdout), err
}
func (s *service) systemctl(ctx context.Context, action string) error {
	_, err := s.run(ctx, "sudo", "systemctl", action, config.ServiceName)
	return err
}
func (s *service) SetRunning(ctx context.Context, running bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if running {
		return s.systemctl(ctx, "start")
	}
	return s.systemctl(ctx, "stop")
}
func (s *service) Restart(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.systemctl(ctx, "restart"); err != nil {
		return "", err
	}
	if err := s.ready(ctx); err != nil {
		return "", err
	}
	return "active", nil
}
func (s *service) Logs(ctx context.Context) (string, error) {
	result, err := s.rt.Run(ctx, []string{"sudo", "-n", "journalctl", "-u", config.ServiceName, "-n", strconv.Itoa(s.cfg.Runtime.LogLines), "--no-pager"}, nil)
	return result.Stdout, err
}
func (s *service) Collect(ctx context.Context) (agentcommon.CollectionResult[agentcommon.RuntimeSnapshot], error) {
	b, err := s.run(ctx, "systemctl", "show", config.ServiceName, "--property=ActiveState", "--value")
	value := strings.TrimSpace(string(b))
	if value == "" && err == nil {
		err = errors.New("empty Shoes service state")
	}
	return agentcommon.CollectionResult[agentcommon.RuntimeSnapshot]{Value: agentcommon.RuntimeSnapshot{Status: value}}, err
}
func (s *service) ready(parent context.Context) error {
	ctx, cancel := context.WithTimeout(parent, 15*time.Minute)
	defer cancel()
	retry := time.NewTicker(15 * time.Second)
	defer retry.Stop()
	for {
		state, err := s.Collect(ctx)
		if err != nil {
			return err
		}
		if state.Value.Status == "failed" || state.Value.Status == "inactive" {
			return errors.New("Shoes service failed to start")
		}
		if s.client.Health(ctx) == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-retry.C:
		}
	}
}
func (s *service) EditServerConfig(ctx context.Context, cmd *pb.EditServerConfig) *commonpb.ServerConfigApplyResult {
	r := &commonpb.ServerConfigApplyResult{NodeId: cmd.GetNodeId(), DesiredRevision: cmd.GetRevision(), Status: "rejected"}
	node, err := protocol.FromProtoUUID(cmd.GetNodeId())
	edit := cmd.GetServerConfig()
	if err != nil || node.IsZero() || node != s.cfg.NodeID || cmd.GetRevision() == 0 || edit == nil {
		r.Error = "invalid Shoes configuration command"
		return r
	}
	opts, err := settings.Decode(edit.GetSettingsJson())
	if err != nil {
		r.Error = err.Error()
		return r
	}
	if raw := edit.GetCascadeJson(); len(raw) > 0 {
		var t settings.Tunnel
		if json.Unmarshal(raw, &t) != nil {
			r.Error = "invalid Shoes cascade"
			return r
		}
		opts.Tunnel = &t
	}
	opts.IPv4Only = !edit.GetOutgoingIpv6()
	s.mu.Lock()
	defer s.mu.Unlock()
	if opts.RequiresGeo() {
		out, e := s.rt.Run(ctx, []string{"sudo", "-n", "sh", "-s"}, []byte(settings.GeoScript))
		if e != nil || opts.PinGeo(out.Stdout) != nil {
			r.Error = "Shoes GeoIP snapshot unavailable"
			return r
		}
	}
	local := s.cfg.Shoes
	content, err := opts.Render(edit.GetEndpointHost(), settings.Integration{AuthSocket: local.AuthSocket, ManagementSocket: local.ManagementSocket})
	if err != nil {
		r.Error = err.Error()
		return r
	}
	file := configfile.File{Path: local.ConfigPath, Run: s.run}
	phase := commonpb.ServerConfigFailure_VALIDATE
	err = file.Apply(ctx, content, nil, func(ctx context.Context) error {
		phase = commonpb.ServerConfigFailure_RESTART
		return s.systemctl(ctx, "restart")
	}, func(ctx context.Context) error {
		phase = commonpb.ServerConfigFailure_TLS
		return s.ready(ctx)
	})
	if err != nil {
		if errors.Is(err, configfile.ErrRestore) {
			phase = commonpb.ServerConfigFailure_RESTORE
		}
		r.Status = "failed"
		r.Error = err.Error()
		r.Failure = agentcommon.ConfigFailure(phase, 0, err)
		return r
	}
	r.Status = "applied"
	r.AppliedRevision = cmd.GetRevision()
	return r
}

func (s *service) health(ctx context.Context) (string, error) {
	state, err := s.Collect(ctx)
	if err != nil {
		return "", err
	}
	if state.Value.Status == "failed" || state.Value.Status == "inactive" {
		return "failed", nil
	}
	if err = s.client.Health(ctx); err != nil {
		if errors.Is(err, native.ErrNotReady) {
			return "pending", nil
		}
		return "", err
	}
	return "ready", nil
}
