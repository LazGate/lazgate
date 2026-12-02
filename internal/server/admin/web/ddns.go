package web

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	auditsvc "laz/internal/server/common/audit"
	"laz/internal/server/common/ddns"
	httpx "laz/internal/server/common/web"
)

func (a *App) ddnsDomains(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Provider ddns.Provider `json:"provider"`
		Token    ddns.Token    `json:"token"`
	}
	if !httpx.DecodeStrict(w, r, &in) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	domains, err := a.ddns.Domains(ctx, in.Provider, in.Token)
	if err != nil {
		ddnsError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, 200, map[string]any{"domains": domains})
}

func (a *App) ddnsList(w http.ResponseWriter, r *http.Request) {
	items, selected, err := a.store.ListDDNS(r.Context())
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	var id *util.UUID
	if !selected.IsZero() {
		id = &selected
	}
	httpx.JSON(w, 200, map[string]any{"items": items, "default_id": id, "providers": ddns.Providers()})
}
func ddnsID(w http.ResponseWriter, r *http.Request) (util.UUID, bool) {
	id, err := util.Parse(chi.URLParam(r, "id"))
	if err != nil || id.IsZero() {
		httpx.Error(w, 400, "invalid id")
		return util.UUID{}, false
	}
	return id, true
}
func ddnsError(w http.ResponseWriter, err error) {
	if errors.Is(err, ddns.ErrNotFound) {
		httpx.Error(w, 404, err.Error())
		return
	}
	if strings.HasPrefix(err.Error(), "DDNS:") {
		httpx.Error(w, 400, err.Error())
		return
	}
	httpx.StoreError(w, err)
}
func (a *App) ddnsSave(w http.ResponseWriter, r *http.Request) {
	var id util.UUID
	if r.Method == http.MethodPut {
		var ok bool
		id, ok = ddnsID(w, r)
		if !ok {
			return
		}
	}
	var in ddns.Input
	if !httpx.Decode(w, r, &in) {
		return
	}
	e, err := a.ddns.Save(r.Context(), id, in)
	if err != nil {
		ddnsError(w, err)
		return
	}
	a.recordAudit(r, auditsvc.Event{Action: "ddns.save", EntityType: "ddns", EntityID: e.ID, Details: map[string]any{"name": e.Name, "provider": e.Provider, "zone": e.Zone()}})
	httpx.JSON(w, 200, e)
}
func (a *App) ddnsCheck(w http.ResponseWriter, r *http.Request) {
	id, ok := ddnsID(w, r)
	if !ok {
		return
	}
	e, err := a.ddns.Check(r.Context(), id)
	if err != nil {
		ddnsError(w, err)
		return
	}
	httpx.JSON(w, 200, e)
}
func (a *App) ddnsDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := ddnsID(w, r)
	if !ok {
		return
	}
	if err := a.ddns.Delete(r.Context(), id); err != nil {
		ddnsError(w, err)
		return
	}
	a.recordAudit(r, auditsvc.Event{Action: "ddns.delete", EntityType: "ddns", EntityID: id})
	httpx.JSON(w, 200, map[string]any{"status": "ok"})
}
func (a *App) ddnsDefault(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID *util.UUID `json:"id"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	var id util.UUID
	if in.ID != nil {
		id = *in.ID
		if id.IsZero() {
			httpx.Error(w, 400, "invalid id")
			return
		}
	}
	if err := a.ddns.SetDefault(r.Context(), id); err != nil {
		ddnsError(w, err)
		return
	}
	a.recordAudit(r, auditsvc.Event{Action: "ddns.default", EntityType: "ddns", EntityID: id})
	httpx.JSON(w, 200, map[string]any{"status": "ok"})
}

func (a *App) ddnsZones(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Provider ddns.Provider `json:"provider"`
		Token    ddns.Token    `json:"token"`
	}
	if !httpx.DecodeStrict(w, r, &in) {
		return
	}
	zones, err := a.ddns.Zones(r.Context(), in.Provider, in.Token)
	if err != nil {
		ddnsError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, 200, map[string]any{"zones": zones})
}
func (a *App) ddnsInspectInstallation(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ddns.Installation
		SSH *struct {
			Host     string `json:"host"`
			Port     int    `json:"port"`
			User     string `json:"user"`
			Password string `json:"password"`
		} `json:"ssh,omitempty"`
	}
	if !httpx.DecodeStrict(w, r, &in) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	if err := in.Installation.Validate(); err != nil {
		ddnsError(w, err)
		return
	}
	if in.IPv4 == "auto" || in.IPv6 == "auto" {
		if in.SSH == nil {
			httpx.Error(w, 400, "DDNS: укажите публичные адреса вручную или параметры SSH сервера")
			return
		}
		if _, err := provisioning.NormalizeServerIP(in.SSH.Host); err != nil {
			httpx.Error(w, 400, "DDNS: некорректный адрес сервера")
			return
		}
		conn, err := provisioning.DialSSH(ctx, provisioning.SSHConfig{Trust: a.store, Host: in.SSH.Host, Port: in.SSH.Port, User: in.SSH.User, Password: in.SSH.Password})
		if err != nil {
			ddnsError(w, err)
			return
		}
		defer conn.Close()
		if err = provisioning.ResolveDDNSAddresses(ctx, &in.Installation, func(ctx context.Context, script string) (string, error) {
			return provisioning.RunSSH(ctx, conn, script)
		}); err != nil {
			ddnsError(w, err)
			return
		}
	}
	plan, err := a.ddns.Preview(ctx, &in.Installation)
	if err != nil {
		ddnsError(w, err)
		return
	}
	if in.SSH != nil {
		plan.Target = in.SSH.Host
		if err = a.store.(ddns.PlanStore).SaveDDNSPlan(ctx, plan); err != nil {
			ddnsError(w, err)
			return
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, 200, map[string]any{"plan": plan, "resolved": in.Installation})
}
