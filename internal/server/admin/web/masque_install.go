package web

import (
	"net/http"

	adminauthsvc "laz/internal/server/admin"
	agentmasque "laz/internal/server/agent/masque"
	workqueue "laz/internal/server/agent/operations"
	httpx "laz/internal/server/common/web"
	store "laz/internal/server/storage"
)

func (a *App) installMasqueNode(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var input agentmasque.InstallRequest
	if !httpx.Decode(w, r, &input) {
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
		a.checkMasqueInstallation(w, r, input)
		return
	}
	if !a.acceptInstallationCheck(w, r, input) {
		return
	}
	if err := input.Validate(); err != nil {
		httpx.ValidationError(w, err)
		return
	}
	if a.masqueInstall == nil {
		httpx.Error(w, http.StatusBadRequest, "установка сервера не настроена")
		return
	}
	op := workqueue.Operation{ID: store.NewID("op"), NodeName: input.NodeName, Kind: "masque.install"}
	if !a.reserveInstall(w, r, op, input.SSHHost, input) {
		return
	}
	principal, _ := adminauthsvc.PrincipalFromContext(r.Context())
	op.Initiator = principal.IdentityID
	a.masqueInstall.StartInstall(r.Context(), a.operations, op, agentmasque.InstallCommand{
		Request: input, ServerURL: a.publicBaseURL, AgentGRPCTarget: a.agentGRPCTarget, AgentDownloadBase: a.agentDownloadBase,
	}, a.publish)
	httpx.JSON(w, http.StatusAccepted, map[string]any{"operation_id": op.ID})
}
