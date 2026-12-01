package operations

import (
	"context"
	"errors"
	"laz/internal/common/diagnostics"
	"log/slog"
	"strings"
	"time"

	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	eventsvc "laz/internal/server/common/events"
	"laz/internal/server/common/model"
)

func finishBootstrap(ctx context.Context, journal OperationJournal, op Operation, nodeID util.UUID, bootstrapErr error, msg *queue.Message, publish func(context.Context, model.Event) model.Event) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	var reason string
	if bootstrapErr != nil {
		msg = nil
		reason = "Failed to prepare the server over SSH: " + diagnostics.Text(bootstrapErr.Error())
		detail := strings.ToLower(bootstrapErr.Error())
		switch {
		case errors.Is(bootstrapErr, provisioning.ErrSSHTrust):
			reason = "SSH_HOST_KEY_UNTRUSTED"
		case strings.Contains(detail, "unable to authenticate"), strings.Contains(detail, "permission denied"):
			reason = "Сервер отклонил SSH-авторизацию. Проверьте имя пользователя и пароль"
		case strings.Contains(detail, "connection refused"):
			reason = "Сервер отклонил подключение к SSH-порту"
		case strings.Contains(detail, "timeout"), errors.Is(bootstrapErr, context.DeadlineExceeded):
			reason = "Сервер не ответил вовремя при подготовке SSH"
		}
	}
	if err := journal.FinishBootstrap(ctx, op.ID, nodeID, reason, msg); err != nil {
		slog.Error("cannot persist SSH bootstrap result", "operation_id", op.ID, "error", err)
		return
	}
	message := "SSH-доступ подготовлен. Установка поставлена в очередь."
	if reason != "" {
		message = reason
	}
	publish(ctx, model.Event{Topic: eventsvc.AdminTopic(op.Initiator), Type: "node.install.bootstrap", EntityType: "node_operation", EntityID: op.ID, Message: message})
}

// StartBootstrap runs only the pre-agent SSH phase outside the request lifetime.
// The persistent journal owns the reservation and subsequent acknowledged steps.
func StartBootstrap(ctx context.Context, journal OperationJournal, op Operation, prepare func(context.Context) (util.UUID, *queue.Message, error), publish func(context.Context, model.Event) model.Event) {
	ctx = context.WithoutCancel(ctx)
	go func() {
		bootstrapCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		if recorder, ok := journal.(provisioning.ActionRecorder); ok {
			bootstrapCtx = provisioning.WithActionRecorder(bootstrapCtx, recorder, op.ID, "install.bootstrap")
		}
		nodeID, msg, err := prepare(bootstrapCtx)
		finishBootstrap(ctx, journal, op, nodeID, err, msg, publish)
	}()
}
