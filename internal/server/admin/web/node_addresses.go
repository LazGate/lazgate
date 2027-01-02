package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"time"

	"laz/internal/common/util"
	hysteriasettings "laz/internal/server/agent/hysteria/settings"
	agentnetwork "laz/internal/server/agent/network"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/ddns"
	"laz/internal/server/common/model"
	httpx "laz/internal/server/common/web"
)

type addressInput struct {
	IPv4 string `json:"ipv4"`
	IPv6 string `json:"ipv6"`
}

func (a *App) nodeAddresses(w http.ResponseWriter, r *http.Request, id util.UUID) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if r.URL.Query().Get("continuation") != "" {
		a.addressContinuation(w, r, id)
		return
	}
	node, err := a.store.GetNode(id)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	if node.Status != model.StatusActive || node.Type != model.NodeTypeNativeShoes && node.Type != model.NodeTypeNativeHy2 && node.Type != model.NodeTypeNativeAmneziaWG {
		httpx.Error(w, 409, "Настройки недоступны для этого сервера")
		return
	}
	if r.Method == http.MethodPost && !a.allowNodeChange(w, r, id) {
		return
	}
	p := operations.SettingsUpdate{NodeID: id}
	endpoint, enabled := "", false
	if node.Type == model.NodeTypeNativeShoes {
		c, e := a.store.GetHysteria2NodeConfig(id)
		if e != nil {
			httpx.StoreError(w, e)
			return
		}
		prev := c
		c.ConfigVersionMS = max(time.Now().UnixMilli(), c.ConfigVersionMS+1)
		c.ConfigErrorID = util.UUID{}
		c.UpdatedAt = time.Now().UTC()
		p.Shoes, p.PreviousShoes = &c, &prev
		endpoint, enabled = c.EndpointHost, c.UseIPv6
	} else if node.Type == model.NodeTypeNativeHy2 {
		c, e := a.store.GetHysteria2NodeConfig(id)
		if e != nil {
			httpx.StoreError(w, e)
			return
		}
		if _, e = hysteriasettings.Settings(c); e != nil {
			httpx.Error(w, 409, "Не удалось прочитать настройки Hysteria2")
			return
		}
		previous := c
		c.ConfigVersionMS = max(time.Now().UnixMilli(), c.ConfigVersionMS+1)
		c.ConfigErrorID = util.UUID{}
		c.UpdatedAt = time.Now().UTC()
		p.Hysteria, p.PreviousHysteria = &c, &previous
		endpoint, enabled = c.EndpointHost, hysteriasettings.OutgoingIPv6Enabled(c)
	} else {
		c, e := a.store.GetAmneziaWGNodeConfig(id)
		if e != nil {
			httpx.StoreError(w, e)
			return
		}
		previous := c
		c.ConfigVersionMS = max(time.Now().UnixMilli(), c.ConfigVersionMS+1)
		c.ConfigErrorID = util.UUID{}
		c.UpdatedAt = time.Now().UTC()
		p.Amnezia, p.PreviousAmnezia = &c, &previous
		endpoint, enabled = c.EndpointHost, c.OutgoingIPv6
	}
	p.Network, err = agentnetwork.View(r.Context(), a.store.(provisioning.NetworkSettingsStore), a.networkDNS(), id, endpoint, enabled)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	addresses, err := a.currentAddresses(r.Context(), id, endpoint, p.Network)
	if err != nil {
		httpx.Error(w, 409, "Не удалось определить текущие адреса домена. Проверьте DNS-записи")
		return
	}
	if r.Method == http.MethodGet {
		view := map[string]any{"endpoint": endpoint, "ip_mode": addresses.IPMode, "ipv4": addresses.IPv4, "ipv6": addresses.IPv6, "ddns": p.Network.DDNS != nil, "automatic_domain": agentnetwork.AutomaticDomain(endpoint), "direct_ip": net.ParseIP(endpoint) != nil, "outgoing_ipv6": p.Network.OutgoingIPv6, "outgoing_ipv6_enabled": enabled}
		view["client_config_may_change"] = agentnetwork.AutomaticDomain(endpoint) || net.ParseIP(endpoint) != nil || p.Amnezia != nil && (p.Network.OutgoingIPv6 == "" || p.Network.OutgoingIPv6 == provisioning.IPv6Auto)
		if raw := r.URL.Query().Get("retry"); raw != "" {
			opID, ok := httpx.ParseUUID(w, raw)
			if !ok {
				return
			}
			if a.operations == nil {
				httpx.Error(w, 503, "Журнал операций недоступен")
				return
			}
			draft, e := a.operations.OperationDraft(r.Context(), opID)
			if e != nil {
				httpx.StoreError(w, e)
				return
			}
			if draft.NodeID != id || draft.AddressChange == nil {
				w.WriteHeader(404)
				return
			}
			view["input_ipv4"], view["input_ipv6"] = draft.AddressChange.IPv4, draft.AddressChange.IPv6
		}
		httpx.JSON(w, 200, view)
		return
	}
	var in addressInput
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
	d.DisallowUnknownFields()
	if d.Decode(&in) != nil || d.Decode(new(any)) != io.EOF {
		httpx.Error(w, 400, "Некорректные параметры настроек")
		return
	}
	if addresses.IPMode == "v4" && in.IPv6 != "" || addresses.IPMode == "v6" && in.IPv4 != "" {
		httpx.Error(w, 400, "Смена IP не меняет выбранный тип адресов")
		return
	}
	p.PreviousAddresses = &operations.AddressChange{Endpoint: endpoint, IPMode: addresses.IPMode, IPv4: addresses.IPv4, IPv6: addresses.IPv6}
	addresses.IPv4, addresses.IPv6 = in.IPv4, in.IPv6
	if err = addresses.ValidateAddresses(); err != nil {
		httpx.Error(w, 400, err.Error())
		return
	}
	if binding := p.Network.DDNS; binding != nil {
		binding.IPv4, binding.IPv6 = addresses.IPv4, addresses.IPv6
	}
	p.AddressChange = &operations.AddressChange{Endpoint: endpoint, IPMode: addresses.IPMode, IPv4: addresses.IPv4, IPv6: addresses.IPv6}
	a.scheduleSettings(w, r, node, p)
}

func (a *App) currentAddresses(ctx context.Context, id util.UUID, endpoint string, network *provisioning.NetworkSettings) (*ddns.Installation, error) {
	if network.DDNS != nil {
		current, err := a.networkDNS().Current(ctx, id, endpoint)
		if err != nil {
			return nil, err
		}
		if current != nil {
			return current, nil
		}
		v := *network.DDNS
		return &v, nil
	}
	v := &ddns.Installation{IPMode: "v4"}
	if ip, err := netip.ParseAddr(endpoint); err == nil {
		if ip.Is4() {
			v.IPv4 = ip.String()
		} else {
			v.IPMode = "v6"
			v.IPv6 = ip.String()
		}
		return v, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", endpoint)
	if err != nil {
		return nil, err
	}
	for _, ip := range ips {
		if ip.Is4() {
			v.IPv4 = ip.String()
		} else {
			v.IPv6 = ip.String()
		}
	}
	if v.IPv4 == "" && v.IPv6 == "" {
		return nil, errors.New("no addresses")
	}
	if v.IPv4 == "" {
		v.IPMode = "v6"
	} else if v.IPv6 != "" {
		v.IPMode = "dual"
	}
	return v, nil
}
