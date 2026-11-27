package web

import (
	"errors"
	"net/http"

	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	httpx "laz/internal/server/common/web"
)

type sshTrustInput struct {
	NodeID   util.UUID `json:"node_id"`
	Host     string    `json:"host"`
	Port     int       `json:"port"`
	Expected string    `json:"expected_key"`
	Key      string    `json:"key"`
}

func (a *App) sshTrust(w http.ResponseWriter, r *http.Request, confirm bool) {
	var input sshTrustInput
	if !httpx.Decode(w, r, &input) {
		return
	}
	if !input.NodeID.IsZero() {
		instance, err := a.store.GetActiveNodeInstance(input.NodeID)
		if err != nil {
			httpx.StoreError(w, err)
			return
		}
		input.Host, input.Port = instance.Host, instance.SSHPort
	}
	host, port, err := provisioning.SSHEndpoint(input.Host, input.Port)
	if err != nil {
		httpx.Error(w, 400, "Некорректный IP-адрес или SSH-порт")
		return
	}
	var expected, key provisioning.SSHHostKey
	if confirm {
		key, err = provisioning.ParseSSHHostKey(input.Key)
		if err == nil && input.Expected != "" {
			expected, err = provisioning.ParseSSHHostKey(input.Expected)
		}
		if err != nil {
			httpx.Error(w, 400, "Некорректный SSH-ключ")
			return
		}
	}
	observed, err := provisioning.ProbeSSHHostKey(r.Context(), host, port)
	if err != nil {
		httpx.Error(w, 502, "Не удалось получить SSH-ключ сервера. Проверьте адрес, порт и доступность SSH.")
		return
	}
	if confirm {
		if key != observed {
			httpx.Error(w, 409, "SSH-ключ изменился. Проверьте и подтвердите его повторно.")
			return
		}
		if err = a.store.ConfirmSSHHostKey(r.Context(), host, port, expected, key); err != nil {
			if errors.Is(err, provisioning.ErrSSHTrust) {
				httpx.Error(w, 409, "Доверенный SSH-ключ изменился. Проверьте его повторно.")
			} else {
				httpx.StoreError(w, err)
			}
			return
		}
		httpx.JSON(w, 200, map[string]bool{"trusted": true})
		return
	}
	known, err := a.store.GetSSHHostKey(host, port)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	httpx.JSON(w, 200, map[string]any{"host": host, "port": port, "key": observed, "expected_key": known, "fingerprint": observed.Fingerprint(), "previous_fingerprint": known.Fingerprint(), "trusted": known == observed})
}
