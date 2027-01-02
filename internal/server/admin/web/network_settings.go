package web

import (
	"encoding/json"
	"errors"
	"laz/internal/common/domainname"
	"laz/internal/common/util"
	"laz/internal/server/agent/common/cascade"
	agentnetwork "laz/internal/server/agent/network"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/ddns"
	httpx "laz/internal/server/common/web"
	"net/http"
)

func (a *App) networkDNS() *ddns.Service {
	if a.ddns != nil {
		return a.ddns
	}
	return ddns.New(a.store)
}

func (a *App) networkEndpoint(r *http.Request, node util.UUID, v *provisioning.NetworkSettings, endpoint string) (string, error) {
	if v == nil {
		return domainname.Host(endpoint)
	}
	if err := v.OutgoingIPv6.Validate(); err != nil {
		return "", errors.New("Некорректный режим исходящего IPv6")
	}
	if v.OutgoingIPv6 == "" {
		v.OutgoingIPv6 = provisioning.IPv6Auto
	}
	if v.DDNS != nil {
		name, err := a.networkDNS().InstallationName(r.Context(), v.DDNS)
		if err != nil {
			return "", err
		}
		if !v.DDNS.PlanID.IsZero() {
			if err = a.networkDNS().AcceptEditPreview(r.Context(), v.DDNS, node); err != nil {
				return "", err
			}
		}
		return name, nil
	}
	return domainname.Host(endpoint)
}
func (a *App) settingsView(w http.ResponseWriter, r *http.Request, view any, id util.UUID, endpoint string, enabled bool) {
	network, err := agentnetwork.View(r.Context(), a.store.(provisioning.NetworkSettingsStore), a.networkDNS(), id, endpoint, enabled)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	var participants []string
	if st, ok := a.store.(cascade.Store); ok {
		state, e := st.CascadeState(r.Context())
		if e != nil {
			httpx.StoreError(w, e)
			return
		}
		for _, related := range state.RelatedNodes(id) {
			if related == id {
				continue
			}
			n, e := a.store.GetNode(related)
			if e != nil {
				httpx.StoreError(w, e)
				return
			}
			participants = append(participants, n.Name)
		}
	}
	writeNetworkView(w, view, network, participants)
}
func writeNetworkView(w http.ResponseWriter, view any, network *provisioning.NetworkSettings, participants ...[]string) {
	raw, err := json.Marshal(view)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	var result map[string]any
	if err = json.Unmarshal(raw, &result); err != nil {
		httpx.StoreError(w, err)
		return
	}
	result["network"] = network
	if len(participants) > 0 {
		result["cascade_servers"] = participants[0]
	}
	httpx.JSON(w, http.StatusOK, result)
}
