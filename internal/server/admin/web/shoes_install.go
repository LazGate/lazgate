package web

import (
	"context"
	shoesconfig "laz/internal/common/protocol/shoes/config"
	"laz/internal/server/agent/linuxsettings"
	"laz/internal/server/agent/provisioning"
	"net/http"
	"time"

	adminauthsvc "laz/internal/server/admin"
	workqueue "laz/internal/server/agent/operations"
	agentshoes "laz/internal/server/agent/shoes"
	httpx "laz/internal/server/common/web"
	store "laz/internal/server/storage"
)

func (a *App) installShoesNode(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	input := agentshoes.InstallRequest{Settings: shoesconfig.Defaults()}
	if !httpx.Decode(w, r, &input) {
		return
	}
	if r.URL.Query().Get("inspect_linux") == "1" {
		if _, ok := adminauthsvc.Authorize(r.Context(), adminauthsvc.PermissionNodesWrite); !ok {
			httpx.Error(w, 403, "Forbidden")
			return
		}
		if _, e := provisioning.NormalizeServerIP(input.SSHHost); e != nil || input.SSHPort < 1 || input.SSHPort > 65535 || input.BootstrapUser == "" || input.BootstrapPassword == "" {
			httpx.Error(w, 400, "Укажите корректный SSH-порт, пользователя и пароль")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		ssh := a.installCheckBase(input.NodeName, input.SSHHost, input.BootstrapUser, input.BootstrapPassword, input.SSHPort).SSH
		conn, e := provisioning.DialSSH(ctx, ssh)
		if e != nil {
			httpx.Error(w, 502, "Cannot inspect Linux network settings")
			return
		}
		defer conn.Close()
		size := input.Settings.Global["quic_socket_buffer"]
		if size < 65536 || size > 16<<20 {
			size = 8 << 20
		}
		info, e := linuxsettings.Inspect(ctx, func(ctx context.Context, script string) (string, error) {
			return provisioning.RunPrivilegedSSH(provisioning.ObservationContext(ctx), conn, script)
		}, r.URL.Query().Get("interface"), size)
		if e != nil {
			httpx.Error(w, 502, "Cannot inspect Linux network settings")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		httpx.JSON(w, 200, info)
		return
	}
	if input.AllowPackageUpgrade == nil {
		httpx.Error(w, http.StatusBadRequest, "Choose whether to allow system package upgrades")
		return
	}
	if input.DDNS != nil {
		name, err := a.ddns.InstallationName(r.Context(), input.DDNS)
		if err != nil {
			ddnsError(w, err)
			return
		}
		input.PublicDomain = name
	}
	if r.URL.Query().Get("check") == "1" {
		a.checkShoesInstallation(w, r, input)
		return
	}
	if !a.acceptInstallationCheck(w, r, input) {
		return
	}
	if err := input.Validate(); err != nil {
		httpx.ValidationError(w, err)
		return
	}
	if a.shoesInstall == nil {
		httpx.Error(w, http.StatusBadRequest, "установка сервера не настроена")
		return
	}
	op := workqueue.Operation{ID: store.NewID("op"), NodeName: input.NodeName, Kind: "shoes.install"}
	if !a.reserveInstall(w, r, op, input.SSHHost, input) {
		return
	}
	principal, _ := adminauthsvc.PrincipalFromContext(r.Context())
	op.Initiator = principal.IdentityID
	a.shoesInstall.StartInstall(r.Context(), a.operations, op, agentshoes.InstallCommand{
		Request: input, ServerURL: a.publicBaseURL, AgentGRPCTarget: a.agentGRPCTarget, AgentDownloadBase: a.agentDownloadBase,
	}, a.publish)
	httpx.JSON(w, http.StatusAccepted, map[string]any{"operation_id": op.ID})
}
