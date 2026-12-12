package provisioning

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
	"laz/internal/common/util"
)

// Stage is a versioned remote plan. Scripts are root-only; the public journal
// contains filtered observations, never this plan or its private inputs.
type Stage struct {
	// InputsProbe is read-only and emits non-secret build inputs. Only its digest is saved.
	InputsProbe string
	KernelBound bool
	ID          string
	Version     int
	Actions     []StageAction
}
type StageAction struct {
	ID     string
	Run    string
	Verify string
	// Recover runs before repeating an interrupted action, after Verify failed.
	Recover string
}
type StageActionObservation struct {
	ID, State, Kind           string
	StartedAtMS, FinishedAtMS int64
	ExitCode                  *int
}
type StageObservation struct {
	Actions      []StageActionObservation
	StartedAtMS  int64
	FinishedAtMS int64
	State        string
	Attempt      int
	BootID       string
	Kernel       string
	Action       string
	ExitCode     *int
	Output       string
}
type stageContextKey struct{}
type stageContext struct {
	Target    util.UUID
	Host      string
	Operation util.UUID
	Retry     util.UUID
	Pending   string
	live      bool
}

func WithStages(ctx context.Context, operation, retry util.UUID) context.Context {
	return context.WithValue(ctx, stageContextKey{}, &stageContext{Operation: operation, Retry: retry})
}

// SetStageTarget binds imported observations to a stable logical VPS identity.
func SetStageTarget(ctx context.Context, target util.UUID) {
	if s, _ := ctx.Value(stageContextKey{}).(*stageContext); s != nil {
		s.Target = target
	}
}
func StagePending(ctx context.Context) string {
	s, _ := ctx.Value(stageContextKey{}).(*stageContext)
	if s == nil {
		return ""
	}
	return s.Pending
}

func StageObservationDelay(ctx context.Context) time.Duration {
	if state, _ := ctx.Value(stageContextKey{}).(*stageContext); state != nil && state.live {
		return 2 * time.Second
	}
	return 10 * time.Second
}

var ErrStagePending = errors.New("remote stage is pending")
var stageIdentifier = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,47}$`)

func (s Stage) validate() error {
	if !stageIdentifier.MatchString(s.ID) || s.Version < 1 || len(s.Actions) == 0 {
		return errors.New("invalid remote stage plan")
	}
	seen := map[string]bool{}
	for _, a := range s.Actions {
		if !stageIdentifier.MatchString(a.ID) || seen[a.ID] || a.Verify == "" || a.Run == "" {
			return errors.New("invalid remote stage action")
		}
		seen[a.ID] = true
	}
	return nil
}

// RunStage reconciles one observation. Reading state never starts a service;
// launch/recovery is a separate, journalled command. The existing queue schedules
// the next observation. A lost launch ACK cannot create a second process.
func RunStage(ctx context.Context, run RunCommand, plan Stage) error {
	if err := plan.validate(); err != nil {
		return err
	}
	state, _ := ctx.Value(stageContextKey{}).(*stageContext)
	if state == nil || state.Operation.IsZero() {
		return errors.New("remote stage requires a persisted operation identity")
	}
	if journal, ok := ctx.Value(actionContextKey{}).(actionContext); ok {
		journal.step = "provision." + plan.ID
		ctx = context.WithValue(ctx, actionContextKey{}, journal)
	}
	pending := func(reason string) error { state.Pending = reason; return ErrStagePending }
	out, err := run(context.WithValue(ctx, observationOnlyKey{}, true), stageObservePlanScript(state.Operation, plan))
	if err != nil {
		if errors.Is(err, ErrSSHTrust) {
			return err
		}
		return pending("Связь потеряна, результат этапа уточняется")
	}
	observation, err := parseStageObservation(out)
	if err != nil {
		return err
	}
	if err = recordStage(ctx, plan, observation); err != nil {
		return err
	}
	switch observation.State {
	case "done":
		return nil
	case "waiting_reboot":
		return pending("Ожидание запланированной перезагрузки сервера")
	case "running", "waiting", "recovering", "verifying":
		state.live = observation.State != "waiting"
		prefix := map[string]string{"running": "Выполняется", "waiting": "Ожидание ресурса:", "recovering": "Восстановление:", "verifying": "Проверка результата:"}[observation.State]
		return pending(prefix + " " + stageTitle(plan.ID) + ", действие " + observation.Action)
	case "intervention":
		if state.Retry.IsZero() {
			return fmt.Errorf("%s: intervention required: %s", plan.ID, observation.Output)
		}
	case "cancelled":
		if state.Retry.IsZero() {
			return errors.New("remote stage cancelled; explicit resume required")
		}
	case "failed", "stopped", "absent", "planned":
	default:
		return fmt.Errorf("remote stage requires intervention: %s", observation.State)
	}
	if observation.Attempt >= 3 && state.Retry.IsZero() {
		return fmt.Errorf("%s: recovery limit reached: %s", plan.ID, observation.Output)
	}
	reason := "Запуск этапа «" + stageTitle(plan.ID) + "»"
	if observation.Attempt > 0 {
		reason = fmt.Sprintf("Восстановление %s, попытка %d; служба остановилась", stageTitle(plan.ID), observation.Attempt+1)
	}
	_, err = run(withActionName(ctx, reason), stageStartScript(state.Operation, state.Retry, plan))
	if err != nil {
		if errors.Is(err, ErrSSHTrust) {
			return err
		}
		var exit *ssh.ExitError
		if errors.As(err, &exit) {
			return fmt.Errorf("stage launch refused: %w", err)
		}
		// A lost ACK must be reconciled before another launch.
		return pending("Результат запуска уточняется: " + executionDiagnostics(ctx, err.Error()))
	}
	if err := recordStage(ctx, plan, StageObservation{State: "running", Action: "start", Attempt: observation.Attempt + 1}); err != nil {
		return err
	}
	state.live = true
	return pending(reason)
}

func parseStageObservation(out string) (StageObservation, error) {
	lines := strings.SplitN(strings.TrimSpace(out), "\n", 8)
	if len(lines) < 7 || lines[0] != "LAZGATE_STAGE_V1" {
		return StageObservation{}, errors.New("invalid remote stage observation")
	}
	n, err := strconv.Atoi(lines[2])
	if err != nil || n < 0 {
		return StageObservation{}, errors.New("invalid stage attempt")
	}
	s := StageObservation{State: lines[1], Attempt: n, BootID: lines[3], Kernel: lines[4], Action: lines[5]}
	if lines[6] != "unknown" {
		v, e := strconv.Atoi(lines[6])
		if e != nil {
			return s, e
		}
		s.ExitCode = &v
	}
	if len(lines) == 8 {
		s.Output = lines[7]
		if parts := strings.SplitN(s.Output, "\n", 2); strings.HasPrefix(parts[0], "META ") {
			fields := strings.Fields(parts[0])
			if len(fields) == 3 {
				start, _ := strconv.ParseInt(fields[1], 10, 64)
				end, _ := strconv.ParseInt(fields[2], 10, 64)
				s.StartedAtMS = start * 1000
				s.FinishedAtMS = end * 1000
			}
			s.Output = ""
			if len(parts) == 2 {
				s.Output = parts[1]
			}
			for strings.HasPrefix(s.Output, "ACTION ") {
				pieces := strings.SplitN(s.Output, "\n", 2)
				f := strings.Fields(pieces[0])
				if len(f) != 7 {
					return s, errors.New("malformed remote action")
				}
				a := StageActionObservation{ID: f[1], State: f[2], Kind: f[3]}
				start, _ := strconv.ParseInt(f[4], 10, 64)
				end, _ := strconv.ParseInt(f[5], 10, 64)
				a.StartedAtMS = start * 1000
				a.FinishedAtMS = end * 1000
				if f[6] != "unknown" {
					code, e := strconv.Atoi(f[6])
					if e != nil {
						return s, e
					}
					a.ExitCode = &code
				}
				s.Actions = append(s.Actions, a)
				s.Output = ""
				if len(pieces) == 2 {
					s.Output = pieces[1]
				}
			}
		}
	}
	return s, nil
}
func recordStage(ctx context.Context, plan Stage, s StageObservation) error {
	j, ok := ctx.Value(actionContextKey{}).(actionContext)
	if !ok {
		return nil
	}
	// Deterministic identity updates one attempt without overwriting earlier ones.
	st := ctx.Value(stageContextKey{}).(*stageContext)
	target := st.Host
	if !st.Target.IsZero() {
		target = st.Target.String()
	}
	key := "stage/" + target + "/" + plan.ID + "/"
	id := st.Operation.Derive(key + "summary/" + strconv.Itoa(s.Attempt))
	a := Action{ID: id, Kind: "stage", Host: st.Host, Name: fmt.Sprintf("%s / %s / attempt %d", plan.ID, s.Action, s.Attempt), Step: "provision." + plan.ID, Executor: "VPS systemd", State: s.State, ExitCode: s.ExitCode, Output: executionDiagnostics(ctx, s.Output), Truncated: strings.Contains(s.Output, "[remote output truncated]"), StartedAtMS: s.StartedAtMS, FinishedAtMS: s.FinishedAtMS}
	if a.StartedAtMS == 0 {
		a.StartedAtMS = time.Now().UnixMilli()
	}
	if s.State == "not_applicable" {
		a.FinishedAtMS = a.StartedAtMS
	}
	if err := j.recorder.RecordAction(ctx, j.messageID, a); err != nil {
		return err
	}
	for _, seen := range s.Actions {
		var definition *StageAction
		for n := range plan.Actions {
			if plan.Actions[n].ID == seen.ID {
				definition = &plan.Actions[n]
				break
			}
		}
		if definition == nil {
			return errors.New("unknown action in remote stage")
		}
		command := definition.Run + "\n# Verify result\n" + definition.Verify
		if seen.Kind == "check" {
			command = definition.Verify
		}
		item := Action{ID: st.Operation.Derive(key + seen.ID + "/" + strconv.Itoa(s.Attempt)), Kind: "ssh", Host: st.Host, Name: seen.ID, Step: "provision." + plan.ID, Executor: "root (systemd)", Command: executionText(ctx, command), State: seen.State, StartedAtMS: seen.StartedAtMS, FinishedAtMS: seen.FinishedAtMS, ExitCode: seen.ExitCode}
		if item.FinishedAtMS == 0 && seen.State == "failed" {
			item.FinishedAtMS = s.FinishedAtMS
		}
		if item.StartedAtMS == 0 {
			item.StartedAtMS = s.StartedAtMS
		}
		if err := j.recorder.RecordAction(ctx, j.messageID, item); err != nil {
			return err
		}
	}
	return nil
}

func CancelStages(ctx context.Context, run RunCommand, permanent ...bool) (bool, error) {
	s, _ := ctx.Value(stageContextKey{}).(*stageContext)
	if s == nil || s.Operation.IsZero() {
		return false, nil
	}
	token := s.Retry.String()
	if len(permanent) > 0 && permanent[0] {
		token = "all"
	}
	out, err := run(DetachedControlContext(CancellationContext(ctx)), stageCancelScript(s.Operation, token))
	return strings.TrimSpace(out) != "STOPPED", err
}

func HasStages(ctx context.Context) bool {
	s, _ := ctx.Value(stageContextKey{}).(*stageContext)
	return s != nil && !s.Operation.IsZero()
}

func StageWorkDirectory(ctx context.Context, name string) (string, error) {
	s, _ := ctx.Value(stageContextKey{}).(*stageContext)
	if s == nil || s.Operation.IsZero() || !stageIdentifier.MatchString(name) {
		return "", errors.New("missing stage operation")
	}
	return stageRoot + "/" + s.Operation.String() + "/artifacts/" + name, nil
}
func WaitForStage(ctx context.Context, reason string) error {
	s, _ := ctx.Value(stageContextKey{}).(*stageContext)
	if s == nil {
		return errors.New(reason)
	}
	s.Pending = reason
	return ErrStagePending
}

func MarkStage(ctx context.Context, id, state, reason string) error {
	if !HasStages(ctx) {
		return nil
	}
	return recordStage(ctx, Stage{ID: id}, StageObservation{State: state, Action: "applicability", Output: reason})
}
func SkipBuildStages(ctx context.Context) error {
	for _, id := range []string{"prepare", "build"} {
		if err := MarkStage(ctx, id, "not_applicable", "Uses a verified prebuilt binary; no local compilation"); err != nil {
			return err
		}
	}
	return nil
}

func stageTitle(id string) string {
	if title, ok := map[string]string{"system": "Обновление системы", "dependencies": "Пакеты и зависимости VPN", "prepare": "Подготовка исходников VPN", "build": "Сборка VPN", "install": "Установка VPN", "compiler": "Пакеты компилятора"}[id]; ok {
		return title
	}
	return id
}

func IsContinuation(ctx context.Context) bool {
	state, _ := ctx.Value(stageContextKey{}).(*stageContext)
	return state != nil && !state.Retry.IsZero()
}
