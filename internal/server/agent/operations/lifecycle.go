package operations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"laz/internal/common/diagnostics"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	agentcommon "laz/internal/server/agent/common"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
)

const ResumeConnect = "resume.connect"
const ResumeNetwork = "resume.network"
const ResumeDNS = "resume.dns"
const ResumeDNSWait = "resume.dns_wait"
const ResumeApply = "resume.apply"
const ResumeCascadePrepare = "resume.cascade_prepare"
const ResumeAgentSettings = "resume.agent_settings"
const ResumeCredentials = "resume.credentials"
const ResumeCascade = "resume.cascade"
const ResumeVerify = "resume.verify"

var ResumeSteps = []string{ResumeConnect, ResumeNetwork, ResumeDNS, ResumeDNSWait, ResumeCascadePrepare, ResumeApply, ResumeAgentSettings, ResumeCredentials, ResumeCascade, ResumeVerify}

type LifecycleStore interface {
	GetNode(util.UUID) (model.Node, error)
	ListNodes() []model.Node
	TransitionNodeStatus(util.UUID, model.Status, model.Status) error
}

type Lifecycle struct {
	Mu             sync.Mutex
	Store          LifecycleStore
	Journal        OperationJournal
	Settings       SettingsUpdateHandler
	Load           func(context.Context, util.UUID) (SettingsUpdate, error)
	Disconnect     func(util.UUID)
	Inspect        func(context.Context, model.Node) error
	Sync           func(context.Context, model.Node) error
	AgentSettings  func(context.Context, util.UUID, model.Node) error
	Cascade        func(context.Context, model.Node) error
	PrepareCascade func(context.Context, model.Node) error
	RelatedNodes   func(context.Context, util.UUID) ([]util.UUID, error)
	CancelPending  func(context.Context, util.UUID) error
	SSHContext     func(context.Context, util.UUID, string) (context.Context, error)
}

// Guard is the single execution policy for queued server mutations. It never
// manufactures an agent cursor or response; canonical state is applied on resume.
func (l *Lifecycle) Guard(ctx context.Context, msg queue.Message) (*Result, error) {
	// A release observation must never be converted into a synthetic success by
	// maintenance policy. Release admission and the host executor own its checks.
	if strings.HasPrefix(msg.Type, "release.") {
		return nil, nil
	}
	var payload struct {
		NodeID util.UUID `json:"node_id"`
		Node   util.UUID `json:"NodeID"`
	}
	if json.Unmarshal(msg.Payload, &payload) != nil {
		return nil, nil
	}
	if payload.NodeID.IsZero() {
		payload.NodeID = payload.Node
	}
	if payload.NodeID.IsZero() {
		return nil, nil
	}
	node, err := l.Store.GetNode(payload.NodeID)
	// Installation reserves an identity before registering the new node.
	if errors.Is(err, storageerrors.ErrNotFound) && (strings.HasPrefix(msg.Type, "reinstall.") || strings.HasPrefix(msg.Type, "shoes.install.") || strings.HasPrefix(msg.Type, "masque.install.") || strings.HasPrefix(msg.Type, "awg.install.") || strings.HasPrefix(msg.Type, "hysteria.install.")) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if node.Status == model.StatusMaintenance {
		if strings.HasPrefix(msg.Type, "reinstall.") {
			return &Result{Status: queue.StatusFailed, KeepOperationLock: true, PublicReason: "Верните сервер из обслуживания перед переустановкой"}, nil
		}
		// Cascade steps orchestrate canonical state and other active participants;
		// their frozen delivery plan suppresses SSH to maintained participants.
		if strings.HasPrefix(msg.Type, "cascade.") {
			return nil, nil
		}
		return &Result{Status: queue.StatusApplied, Output: []byte("На обслуживании: выполнение на сервере пропущено")}, nil
	}
	if node.Status == model.StatusResuming && !strings.HasPrefix(msg.Type, "resume.") {
		return &Result{Status: queue.StatusPending, RetryAt: time.Now().Add(3 * time.Second)}, nil
	}
	return nil, nil
}

func (l *Lifecycle) Enter(ctx context.Context, id util.UUID) error {
	l.Mu.Lock()
	defer l.Mu.Unlock()
	n, err := l.Store.GetNode(id)
	if err != nil {
		return err
	}
	if n.Status != model.StatusActive && n.Status != model.StatusMaintenance {
		return errors.New("Сервер не может перейти на обслуживание в текущем состоянии")
	}
	// Do not interrupt an SSH operation that cannot be cancelled through the stream.
	if op, err := l.Journal.ActiveOperation(ctx, id); err == nil && !strings.HasSuffix(op.Kind, ".restart") {
		return errors.New("Дождитесь завершения текущей операции перед переходом на обслуживание")
	}
	if n.Status == model.StatusActive {
		if err = l.Store.TransitionNodeStatus(id, model.StatusActive, model.StatusMaintenance); err != nil {
			return err
		}
	}
	l.Disconnect(id)
	return l.CancelPending(ctx, id)
}

func (l *Lifecycle) Resume(ctx context.Context, id, initiator util.UUID, sshIP string) (util.UUID, error) {
	l.Mu.Lock()
	defer l.Mu.Unlock()
	n, err := l.Store.GetNode(id)
	if err != nil {
		return util.UUID{}, err
	}
	if n.Status != model.StatusMaintenance {
		return util.UUID{}, errors.New("Сервер не находится на обслуживании")
	}
	sshIP, _, err = provisioning.SSHEndpoint(sshIP, 22)
	if err != nil {
		return util.UUID{}, errors.New("Укажите корректный IPv4 или IPv6 для SSH-доступа")
	}
	p, err := l.Load(ctx, id)
	if err != nil {
		return util.UUID{}, err
	}
	p.OperationID, p.NodeID, p.Initiator, p.Resuming = util.New(), id, initiator, true
	p.TemporarySSHIP = sshIP
	var related []util.UUID
	if l.RelatedNodes != nil {
		related, err = l.RelatedNodes(ctx, id)
		if err != nil {
			return util.UUID{}, err
		}
	}
	if err = l.Store.TransitionNodeStatus(id, model.StatusMaintenance, model.StatusResuming); err != nil {
		return util.UUID{}, err
	}
	err = l.Journal.StartOperation(ctx, Operation{ID: p.OperationID, NodeID: id, NodeName: n.Name, Initiator: initiator, Kind: "node.resume", LockNodeIDs: related}, "node:"+id.String(), p.Message(ResumeConnect))
	if err != nil {
		_ = l.Store.TransitionNodeStatus(id, model.StatusResuming, model.StatusMaintenance)
	}
	l.Disconnect(id)
	return p.OperationID, err
}

func (l *Lifecycle) Handle(ctx context.Context, msg queue.Message) (Result, error) {
	l.Mu.Lock()
	defer l.Mu.Unlock()
	var p SettingsUpdate
	if err := json.Unmarshal(msg.Payload, &p); err != nil {
		return Result{Status: queue.StatusFailed, PublicReason: "Не удалось прочитать настройки возвращения"}, nil
	}
	n, err := l.Store.GetNode(p.NodeID)
	if err != nil {
		return Result{}, err
	}
	if n.Status == model.StatusActive && msg.Type == ResumeVerify {
		return Result{Status: queue.StatusApplied}, nil
	}
	if n.Status != model.StatusResuming {
		return Result{Status: queue.StatusFailed, PublicReason: "Возвращение в работу отменено"}, nil
	}
	ctx = agentcommon.ResumeContext(ctx)
	if l.SSHContext != nil {
		ctx, err = l.SSHContext(ctx, n.ID, p.TemporarySSHIP)
		if err != nil {
			return Result{}, err
		}
	}
	var reason string
	var next string
	switch msg.Type {
	case ResumeConnect:
		err = l.Inspect(ctx, n)
		next = ResumeNetwork
	case ResumeNetwork:
		reason, err = l.Settings.Prepare(ctx, &p)
		next = ResumeDNS
	case ResumeDNS:
		err = l.Settings.DNS(ctx, p, false)
		next = ResumeDNSWait
	case ResumeDNSWait:
		err = l.Settings.WaitDNS(ctx, p)
		if err != nil && time.Now().UnixMilli() < p.DNSDeadlineMS {
			return Result{Status: queue.StatusPending, RetryAt: time.Now().Add(10 * time.Second)}, nil
		}
		next = ResumeCascadePrepare
	case ResumeCascadePrepare:
		if l.PrepareCascade != nil {
			err = l.PrepareCascade(ctx, n)
		}
		next = ResumeApply
	case ResumeApply:
		reason, err = l.Settings.Apply(ctx, msg.ID, p, false)
		next = ResumeAgentSettings
	case ResumeAgentSettings:
		if l.AgentSettings != nil {
			err = l.AgentSettings(ctx, msg.ID, n)
		}
		next = ResumeCredentials
	case ResumeCredentials:
		err = l.Sync(ctx, n)
		next = ResumeCascade
	case ResumeCascade:
		if l.Cascade != nil {
			err = l.Cascade(ctx, n)
		}
		next = ResumeVerify
	case ResumeVerify:
		err = l.Inspect(ctx, n)
		if err == nil {
			reason, err = l.Settings.Publish(p)
		}
		if err == nil && reason == "" {
			err = l.Store.TransitionNodeStatus(n.ID, model.StatusResuming, model.StatusActive)
		}
		if err == nil && reason == "" {
			l.Disconnect(n.ID)
		}
	default:
		reason = "Неизвестный этап возвращения в работу"
	}
	if err != nil && (msg.Type == ResumeConnect || msg.Type == ResumeCredentials) && time.Since(msg.CreatedAt) < time.Minute {
		return Result{Status: queue.StatusPending, RetryAt: time.Now().Add(3 * time.Second)}, nil
	}
	if err != nil || reason != "" {
		if reason == "" {
			reason = fmt.Sprintf("Сервер %s: %s. Восстановите связь с сервером и проверьте его настройки", n.Name, diagnostics.Text(err.Error()))
		}
		if e := l.Store.TransitionNodeStatus(n.ID, model.StatusResuming, model.StatusMaintenance); e != nil {
			return Result{}, e
		}
		l.Disconnect(n.ID)
		return Result{Status: queue.StatusFailed, PublicReason: reason}, nil
	}
	r := Result{Status: queue.StatusApplied}
	if msg.Type == ResumeApply {
		r.ConfigurationEvidence = map[string]any{"applied": p.evidence(false)}
	}
	if next != "" {
		r.Next = []queue.Message{p.Message(next)}
	}
	return r, nil
}

// Recover a crash between the status transition and queue commit, or an expired operation.
func (l *Lifecycle) Reconcile(ctx context.Context) error {
	l.Mu.Lock()
	defer l.Mu.Unlock()
	for _, n := range l.Store.ListNodes() {
		if n.Status != model.StatusResuming {
			continue
		}
		op, err := l.Journal.ActiveOperation(ctx, n.ID)
		if err == nil && op.Kind == "node.resume" {
			continue
		}
		if err = l.Store.TransitionNodeStatus(n.ID, model.StatusResuming, model.StatusMaintenance); err != nil {
			return err
		}
		l.Disconnect(n.ID)
	}
	return nil
}
