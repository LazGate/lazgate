package provisioning

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning/uninstall"

	"golang.org/x/crypto/ssh"
)

type ReceiptDelivery struct {
	URL          string     `json:"url"`
	Operation    util.UUID  `json:"operation"`
	Installation util.UUID  `json:"installation"`
	HostKey      SSHHostKey `json:"host_key"`
	Permit       string     `json:"permit"`
	ProbeHash    string     `json:"probe_hash"`
	AckHash      string     `json:"ack_hash"`
}
type receiptDeliveryKey struct{}

func fullCleanup(kind string) bool { return kind == "vpn.cleanup" || kind == "hysteria2.uninstall" }

func WithReceiptDelivery(ctx context.Context, build func(util.UUID, util.UUID, SSHHostKey) *ReceiptDelivery, installation util.UUID, key SSHHostKey) context.Context {
	marker, ok := ctx.Value(operationMarkerContextKey{}).(operationMarkerContext)
	if !ok || build == nil || !fullCleanup(marker.Kind) {
		return ctx
	}
	return context.WithValue(ctx, receiptDeliveryKey{}, build(marker.ID, installation, key))
}

var ErrCleanupIntervention = errors.New("cleanup requires intervention")

// RunUninstall uses a root systemd executor, never the removable VPN agent.
// A durable receipt precedes the result frame. The root executor deletes that
// receipt only after the control plane has persisted the observed result.
func RunUninstall(ctx context.Context, conn *ssh.Client, component uninstall.Component, installation util.UUID) (runErr error) {
	if _, ok := ctx.Value(actionContextKey{}).(actionContext); !ok {
		return errors.New("cleanup requires a durable operation journal")
	}
	script, err := uninstall.CleanupScript(component, installation)
	if err != nil {
		return err
	}
	marker, ok := ctx.Value(operationMarkerContextKey{}).(operationMarkerContext)
	if !ok || marker.ID.IsZero() {
		return errors.New("cleanup requires an operation identity")
	}
	if dst, _ := ctx.Value(receiptDeliveryKey{}).(*ReceiptDelivery); fullCleanup(marker.Kind) && (dst == nil || dst.URL == "" || dst.HostKey == "") {
		return errors.New("для полной очистки настройте PublicBaseURL и доверенный ключ SSH для доставки квитанции")
	}
	script = "export LAZGATE_OPERATION_ID=" + util.ShellQuote(marker.ID.String()) + "\nexport LAZGATE_OPERATION_KIND=" + util.ShellQuote(marker.Kind) + "\nexport LAZGATE_OPERATION_MARKER_SOURCE=" + util.ShellQuote(base64.StdEncoding.EncodeToString([]byte(operationMarkerSource))) + "\n" + script
	if replacement := ReinstallationFromContext(ctx); !replacement.Next.IsZero() {
		if !replacement.PriorOperation.IsZero() {
			ancestors, e := json.Marshal(replacement.Ancestors)
			if e != nil {
				return e
			}
			script = "export LAZGATE_REINSTALL_ANCESTORS=" + util.ShellQuote(string(ancestors)) + "\n" + script
			script = "export LAZGATE_REINSTALL_PRIOR_OPERATION=" + util.ShellQuote(replacement.PriorOperation.String()) + "\nexport LAZGATE_REINSTALL_PRIOR_ID=" + util.ShellQuote(replacement.PriorReplacement.String()) + "\n" + script
		}
		script = "export LAZGATE_REINSTALL_NEXT=" + util.ShellQuote(replacement.Next.String()) + "\n" + script
	}
	if lineage, ok := ctx.Value(installationCleanupKey{}).([]ReinstallationOwner); ok {
		raw, e := json.Marshal(lineage)
		if e != nil {
			return e
		}
		script = "export LAZGATE_CLEANUP_LINEAGE=" + util.ShellQuote(string(raw)) + "\n" + script
	}
	var delivery []byte
	if dst, _ := ctx.Value(receiptDeliveryKey{}).(*ReceiptDelivery); dst != nil {
		delivery, err = json.Marshal(dst)
		if err != nil {
			return err
		}
		script = "export LAZGATE_RECEIPT_INPUT=" + strconv.Itoa(len(delivery)) + "\n" + script
	}
	unit := "lazgate-cleanup-" + installation.String()
	command, details := stagedCleanupCommand(conn, unit, "cleanup-vpn.sh", script)
	if len(delivery) > 0 {
		details.Command += "\n# stdin: данные подтверждения квитанции панели"
	}
	finish, err := beginSSHAction(withActionName(ctx, "Clean VPS; preserve node registration"), "root", details)
	if err != nil {
		return err
	}
	defer func() { runErr = errors.Join(runErr, finish(runErr)) }()
	session, err := conn.NewSession()
	if err != nil {
		return err
	}
	defer session.Close()
	stopped := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stopped()
	stdout, err := session.StdoutPipe()
	if err != nil {
		return err
	}
	stdin, err := session.StdinPipe()
	if err != nil {
		return err
	}
	defer stdin.Close()
	var stderr sshOutput
	session.Stderr = &stderr
	if err = session.Start(command); err != nil {
		return err
	}
	// Frame the script separately from subsequent ACK messages. The launcher
	// reads exactly this many bytes, leaving stdin available to the executor.
	if _, err = io.WriteString(stdin, script); err != nil {
		return fmt.Errorf("send cleanup script: %w", err)
	}
	if len(delivery) > 0 {
		if _, err = stdin.Write(delivery); err != nil {
			return err
		}
	}
	var output strings.Builder
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 4096), maxSSHOutput)
	confirmed := false
	type remoteAction struct {
		details     *sshActionDetails
		finish      func(error) error
		output      sshOutput
		stopPreview func()
	}
	var actions []*remoteAction
	defer func() {
		for n := len(actions) - 1; n >= 0; n-- {
			actions[n].stopPreview()
			actions[n].details.Output = actions[n].output.String()
			runErr = errors.Join(runErr, actions[n].finish(errors.New("root command result was not received")))
		}
	}()
	journal := ctx.Value(actionContextKey{}).(actionContext)
	completed := map[string]bool{}
	var stage *Action
	finishStage := func(failure error) error {
		if stage == nil {
			return nil
		}
		stage.State = "done"
		if failure != nil {
			stage.State = "failed"
			stage.Output = executionDiagnostics(ctx, failure.Error())
		}
		if stage.FinishedAtMS == 0 {
			stage.FinishedAtMS = time.Now().UnixMilli()
		}
		err := journal.recorder.RecordAction(context.WithoutCancel(ctx), journal.messageID, *stage)
		stage = nil
		return err
	}
	defer func() { runErr = errors.Join(runErr, finishStage(runErr)) }()
	var purpose, scriptDisplay, stageFailure string
	for scanner.Scan() {
		line := scanner.Text()
		// Older saved procedures glued the exit frame to unterminated stdout.
		if len(actions) > 0 {
			if prefix, frame, ok := splitCleanupExit(line); ok {
				_, _ = actions[len(actions)-1].output.Write([]byte(prefix))
				line = frame
			}
		}
		if output.Len()+len(line)+1 > maxSSHOutput {
			_ = conn.Close()
			return errors.New("cleanup output exceeded capture limit; root receipt retained")
		}
		output.WriteString(line)
		output.WriteByte('\n')
		if raw, ok := strings.CutPrefix(line, "LAZGATE_CLEANUP_STAGE_SAVED "); ok && len(actions) == 0 {
			saved, e := parseCleanupStage(installation, raw, true)
			if e != nil {
				return e
			}
			completed[saved.Name] = true
			if e = journal.recorder.RecordAction(ctx, journal.messageID, *saved); e != nil {
				return e
			}
		} else if raw, ok := strings.CutPrefix(line, "LAZGATE_CLEANUP_STAGE_BEGIN "); ok && len(actions) == 0 {
			if stage != nil {
				return errors.New("overlapping cleanup stages")
			}
			stage, err = parseCleanupStage(installation, raw, false)
			if err != nil {
				return err
			}
			if err = journal.recorder.RecordAction(ctx, journal.messageID, *stage); err != nil {
				return err
			}
		} else if end, ok := strings.CutPrefix(line, "LAZGATE_CLEANUP_STAGE_DONE "); ok && len(actions) == 0 {
			finished, e := strconv.ParseInt(end, 10, 64)
			if e != nil || stage == nil || finished < stage.StartedAtMS {
				return errors.New("invalid cleanup stage completion")
			}
			completed[stage.Name] = true
			stage.FinishedAtMS = finished
			if err := finishStage(nil); err != nil {
				return err
			}
		} else if reason, ok := strings.CutPrefix(line, "LAZGATE_CLEANUP_STAGE_ERROR "); ok && len(actions) == 0 {
			var message string
			if err := json.Unmarshal([]byte(reason), &message); err != nil {
				return err
			}
			stageFailure = executionDiagnostics(ctx, message)
			if err := finishStage(errors.New(message)); err != nil {
				return err
			}
		} else if raw, ok := strings.CutPrefix(line, "LAZGATE_ACTION_SCRIPT "); ok {
			if err = json.Unmarshal([]byte(raw), &scriptDisplay); err != nil {
				return err
			}
		} else if raw, ok := strings.CutPrefix(line, "LAZGATE_ACTION_START_ERROR "); ok && len(actions) > 0 {
			var reason string
			if err = json.Unmarshal([]byte(raw), &reason); err != nil {
				return err
			}
			action := actions[len(actions)-1]
			actions = actions[:len(actions)-1]
			action.stopPreview()
			action.details.Output = action.output.String()
			action.details.ErrorOutput = reason
			if err = action.finish(errors.New(reason)); err != nil {
				return err
			}
		} else if name, ok := strings.CutPrefix(line, "LAZGATE_ACTION_NAME "); ok {
			purpose = name
		} else if command, ok := strings.CutPrefix(line, "LAZGATE_ACTION_BEGIN "); ok {
			command, err = readCleanupCommand(scanner, command, &output)
			if err != nil {
				return err
			}
			detail := &sshActionDetails{Host: details.Host, Command: command}
			commandCtx := CancellationContext(ctx)
			if stage != nil {
				child := journal
				child.step = stage.Step
				commandCtx = context.WithValue(commandCtx, actionContextKey{}, child)
			}
			if purpose == "" && stage != nil && stage.Name == "resources" && component == uninstall.Amnezia && command == "ip -j link show" {
				// Older saved procedures predate the optional purpose frame.
				purpose = "Check whether awg0 remains after tunnel removal"
			}
			if purpose == "" {
				purpose = legacyCleanupCommandPurpose(command)
			}
			detail.Kind = "ssh.exec"
			if strings.HasPrefix(command, "/bin/sh ") {
				detail.Kind = "ssh.sh"
			}
			if scriptDisplay != "" {
				detail.Command, detail.Kind = nestedCleanupScript(ctx, scriptDisplay, command)
				scriptDisplay = ""
			}
			complete, e := beginSSHAction(withActionName(commandCtx, executionText(ctx, purpose)), "root", detail)
			purpose = ""
			if e != nil {
				_ = conn.Close()
				return e
			}
			action := &remoteAction{details: detail, finish: complete}
			action.stopPreview = observeSSHOutput(commandCtx, &action.output, &sshOutput{}, detail.preview)
			actions = append(actions, action)
		} else if status, ok := strings.CutPrefix(line, "LAZGATE_ACTION_EXIT "); ok {
			fields := strings.Fields(status)
			if len(fields) != 2 || len(actions) == 0 {
				_ = conn.Close()
				return errors.New("invalid root action result")
			}
			code, e := strconv.Atoi(fields[0])
			if e != nil {
				return e
			}
			action := actions[len(actions)-1]
			actions = actions[:len(actions)-1]
			action.stopPreview()
			action.details.ProcessExitCode = &code
			action.details.Output = action.output.String()
			var actionErr error
			if fields[1] != "1" {
				actionErr = fmt.Errorf("root command exited %d", code)
			}
			if e = action.finish(actionErr); e != nil {
				_ = conn.Close()
				return e
			}
		} else if len(actions) > 0 {
			_, _ = actions[len(actions)-1].output.Write([]byte(line + "\n"))
		}
		if line == "LAZGATE_CLEANUP_RESULT_V1 success" && len(actions) == 0 && stage != nil && stage.Name == "confirm" {
			if len(delivery) > 0 && !(completed["resources"] && completed["shared"] && completed["account"]) {
				return errors.New("incomplete cleanup result; receipt retained")
			}
			if confirmed {
				_ = conn.Close()
				return errors.New("duplicate cleanup result")
			}
			details.Output = output.String()
			// This is an observed resource-cleanup result; the final exit code below
			// separately confirms acknowledgement and receipt removal.
			err = finish(nil)
			if err != nil {
				_ = conn.Close()
				return fmt.Errorf("persist cleanup result; receipt retained: %w", err)
			}
			if err = recordCleanupReceipt(ctx, installation); err != nil {
				return err
			}
			if _, err = fmt.Fprintln(stdin, "ACK"); err != nil {
				return err
			}
			confirmed = true
		}
	}
	if err = scanner.Err(); err != nil {
		return err
	}
	err = session.Wait()
	details.Output = output.String()
	details.ErrorOutput = stderr.String()
	details.Truncated = stderr.overflow
	var exit *ssh.ExitError
	if err == nil {
		code := 0
		details.ProcessExitCode = &code
	} else if errors.As(err, &exit) {
		code := exit.ExitStatus()
		details.ProcessExitCode = &code
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil && exit != nil && (strings.Contains(stageFailure, "symlink at managed path:") || strings.Contains(stageFailure, "symlink ancestor:") || strings.Contains(stageFailure, "unknown provenance:")) {
		return fmt.Errorf("%w: %s", ErrCleanupIntervention, stageFailure)
	}
	if err != nil {
		return fmt.Errorf("cleanup failed: %w: %s", classifyCommandFailure(err, details.ErrorOutput), executionDiagnostics(ctx, details.ErrorOutput))
	}
	if !confirmed {
		return errors.New("root executor did not provide a confirmed cleanup result")
	}
	return nil
}

type cleanupReceipts interface {
	CleanupReceipt(context.Context, util.UUID, util.UUID) (bool, error)
	RecordCleanupReceipt(context.Context, util.UUID, util.UUID) error
}

// CleanupObserved imports an already received root result. It never authorizes
// another remote mutation or relies on a still-open management SSH connection.
func CleanupObserved(ctx context.Context, installation util.UUID) (bool, error) {
	journal, ok := ctx.Value(actionContextKey{}).(actionContext)
	if !ok {
		return false, nil
	}
	receipts, ok := journal.recorder.(cleanupReceipts)
	if !ok {
		return false, nil
	}
	return receipts.CleanupReceipt(ctx, journal.messageID, installation)
}
func recordCleanupReceipt(ctx context.Context, installation util.UUID) error {
	journal, ok := ctx.Value(actionContextKey{}).(actionContext)
	if !ok {
		return errors.New("cleanup journal unavailable")
	}
	receipts, ok := journal.recorder.(cleanupReceipts)
	if !ok {
		return errors.New("cleanup receipt storage unavailable")
	}
	return receipts.RecordCleanupReceipt(ctx, journal.messageID, installation)
}

// Saved procedures use Python shlex.join, which quotes multiline arguments
// across physical lines. Consume the entire header before processing output.
func readCleanupCommand(scanner *bufio.Scanner, line string, output *strings.Builder) (string, error) {
	var command strings.Builder
	var quote rune
	for {
		command.WriteString(line)
		for _, c := range line {
			if quote == 0 && (c == '\'' || c == '"') {
				quote = c
			} else if c == quote {
				quote = 0
			}
		}
		if quote == 0 {
			return command.String(), nil
		}
		if !scanner.Scan() {
			return "", errors.New("incomplete cleanup command header")
		}
		line = scanner.Text()
		if output.Len()+len(line)+1 > maxSSHOutput {
			return "", errors.New("cleanup command exceeded capture limit")
		}
		output.WriteString(line)
		output.WriteByte('\n')
		command.WriteByte('\n')
	}
}

var cleanupPurposes = map[string]string{
	"resources": "Удаление ресурсов выбранной установки VPN",
	"shared":    "Проверка и очистка общих компонентов",
	"account":   "Завершение работы с управляющей учётной записью",
	"confirm":   "Подтверждение результата очистки",
}

var legacyFirewallName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)
var legacyPackageName = regexp.MustCompile(`^[a-z0-9][a-z0-9+.\-]*(:[a-z0-9-]+)?$`)

// Match the argv layouts emitted by the saved procedure. Rule operands can
// include quoted comments and addresses, which do not belong in the title.
func legacyFirewallPurpose(command string) string {
	args := strings.Fields(strings.TrimPrefix(command, "env LC_ALL=C "))
	if len(args) < 2 || (args[0] != "iptables" && args[0] != "ip6tables") {
		return ""
	}
	family := "IPv4"
	if args[0] == "ip6tables" {
		family = "IPv6"
	}
	args = args[1:]
	if len(args) >= 2 && args[0] == "-w" {
		if _, err := strconv.ParseUint(args[1], 10, 32); err != nil {
			return ""
		}
		args = args[2:]
	}
	table := "filter"
	if len(args) >= 2 && args[0] == "-t" && legacyFirewallName.MatchString(args[1]) {
		table = args[1]
		args = args[2:]
	}
	scope := fmt.Sprintf("таблицы %s (%s)", table, family)
	if len(args) == 1 && args[0] == "-S" {
		return "Проверить правила " + scope
	}
	if len(args) < 2 || !legacyFirewallName.MatchString(args[1]) {
		return ""
	}
	chain := args[1] + " " + scope
	switch args[0] {
	case "-S":
		return "Проверить правила цепочки " + chain
	case "-C":
		return "Проверить наличие правила в цепочке " + chain
	case "-D":
		return "Удалить правило из цепочки " + chain
	case "-I":
		return "Вставить правило в цепочку " + chain
	case "-F":
		return "Очистить цепочку " + chain
	case "-X":
		return "Удалить пустую цепочку " + chain
	}
	return ""
}

// Saved procedures may predate action names. Recognize their direct commands,
// and retain the target so different checks have distinct titles.
func legacyCleanupCommandPurpose(command string) string {
	if purpose := legacyFirewallPurpose(command); purpose != "" {
		return purpose
	}
	// shlex.join quotes the format argument because it contains a dollar sign.
	if pkg, ok := strings.CutPrefix(command, "dpkg-query -W '-f=${db:Status-Status}' "); ok && legacyPackageName.MatchString(pkg) {
		return "Проверить состояние пакета " + pkg
	}
	for _, pair := range [][2]string{
		{"systemctl show -p LoadState --value ", "Проверить наличие службы "},
		{"systemctl show -p ActiveState --value ", "Проверить состояние службы "},
		{"systemctl stop ", "Остановить службу "}, {"systemctl disable ", "Отключить автозапуск "},
		{"userdel ", "Удалить учётную запись "}, {"groupdel ", "Удалить группу "},
		{"awg-quick down ", "Отключить туннель по конфигурации "},
		{"dpkg --purge ", "Удалить пакет и его конфигурацию "},
		{"systemctl reload ", "Применить конфигурацию службы "},
	} {
		if target, ok := strings.CutPrefix(command, pair[0]); ok && len(strings.Fields(target)) == 1 {
			return pair[1] + target
		}
	}
	if command == "systemctl daemon-reload" {
		return "Перечитать определения служб systemd"
	}
	// Do not copy arbitrary shell operands or inline scripts into a card title.
	program, _, _ := strings.Cut(command, " ")
	return "Запустить " + program + " из сохранённой процедуры"
}

// Only recognize a complete trailing exit frame from a saved procedure.
func splitCleanupExit(line string) (string, string, bool) {
	const marker = "LAZGATE_ACTION_EXIT "
	i := strings.LastIndex(line, marker)
	if i <= 0 {
		return "", "", false
	}
	code, allowed, ok := strings.Cut(line[i+len(marker):], " ")
	if !ok || (allowed != "0" && allowed != "1") {
		return "", "", false
	}
	if _, err := strconv.Atoi(code); err != nil {
		return "", "", false
	}
	return line[:i], line[i:], true
}
