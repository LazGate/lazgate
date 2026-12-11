package web

import (
	"net/http"

	adminauth "laz/internal/server/admin"
	agentamnezia "laz/internal/server/agent/amnezia"
	workqueue "laz/internal/server/agent/operations"
	httpx "laz/internal/server/common/web"
	store "laz/internal/server/storage"
)

func (a *App) installAWGNode(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var input agentamnezia.AWGRequest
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
		input.EndpointHost = name
		if input.Settings != nil {
			input.Settings.EndpointHost = name
		}
	}
	if r.URL.Query().Get("check") == "1" {
		a.checkAWGInstallation(w, r, input)
		return
	}
	if !a.acceptInstallationCheck(w, r, input) {
		return
	}
	if a.awgInstall == nil {
		httpx.Error(w, http.StatusServiceUnavailable, "provisioning unavailable")
		return
	}
	id := store.NewID("op")
	op := workqueue.Operation{ID: id, NodeName: input.NodeName, Kind: "amneziawg.install"}
	if !a.reserveInstall(w, r, op, input.SSHHost, input) {
		return
	}
	principal, _ := adminauth.PrincipalFromContext(r.Context())
	op.Initiator = principal.IdentityID
	a.awgInstall.StartInstall(r.Context(), a.operations, op, input, a.publicBaseURL, a.agentGRPCTarget, a.agentDownloadBase, a.publish)
	httpx.JSON(w, http.StatusAccepted, map[string]any{"operation_id": id})
}
