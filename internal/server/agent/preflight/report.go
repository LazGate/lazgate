package preflight

import (
	"errors"
	"laz/internal/common/diagnostics"
	"laz/internal/server/agent/provisioning"
	"net"
	"strings"
)

func sshAdvice(err error) string {
	if errors.Is(err, provisioning.ErrSSHTrust) {
		return "Ключ SSH не подтверждён или изменился. Проверьте, что это нужный сервер, затем подтвердите его ключ в диалоге SSH."
	}
	if err != nil && strings.Contains(err.Error(), "unable to authenticate") {
		return "SSH доступен, но вход отклонён. Исправьте пользователя или пароль и проверьте, разрешён ли вход по паролю для этого пользователя."
	}
	if err != nil && strings.Contains(err.Error(), "connection refused") {
		return "Сервер отклонил TCP-соединение. Проверьте SSH-порт и запустите службу SSH на целевом сервере."
	}
	var timeout net.Error
	if errors.As(err, &timeout) && timeout.Timeout() {
		return "SSH не ответил вовремя. Проверьте IP-адрес и разрешите входящий SSH-порт в firewall сервера и провайдера для адреса сервера сервиса."
	}
	return "Проверьте IP-адрес, SSH-порт, пользователя и пароль. Разрешите SSH-доступ с сервера сервиса; при смене ключа подтвердите новый ключ только после проверки сервера."
}

func advice(id string) string {
	switch {
	case strings.HasPrefix(id, "management:"), strings.HasPrefix(id, "server"):
		return "Восстановите связь с указанным сервером и повторите проверку. Если сервер временно не используется, переведите его на обслуживание."
	case id == "network":
		return "Проверьте публичный адрес, выбранную запись DDNS и доступность указанных IP-адресов. Исправьте параметр, указанный в причине."
	case id == "cascade":
		return "Проверьте подсети и состав связанных каскадов. Подсети входного и выходного серверов не должны пересекаться."
	default:
		return "Вернитесь к настройкам и исправьте параметр, указанный в причине, затем повторите проверку."
	}
}

func (r *Report) Add(c Check, err error, secrets ...string) {
	c.Status = "success"
	if err != nil {
		c.Status = "error"
		c.Detail = diagnostics.Text(err.Error(), secrets...)
		r.OK = false
	}
	if err == nil {
		c.Recommendation = ""
	}
	r.Checks = append(r.Checks, c)
}
