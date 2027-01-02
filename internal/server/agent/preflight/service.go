// Package preflight performs read-only checks before settings are applied.
package preflight

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"laz/internal/common/diagnostics"
	hyconfig "laz/internal/common/protocol/hysteria/config"
	hyweb "laz/internal/common/protocol/hysteria/web"
	masqueconfig "laz/internal/common/protocol/masque/config"
	shoesconfig "laz/internal/common/protocol/shoes/config"
	"laz/internal/common/util"
	"laz/internal/server/agent/common/cascade"
	hysettings "laz/internal/server/agent/hysteria/settings"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/model"

	"gopkg.in/yaml.v3"
)

type Check struct {
	ID             string            `json:"id"`
	Title          string            `json:"title"`
	Status         string            `json:"status"`
	Detail         string            `json:"detail,omitempty"`
	NodeName       string            `json:"node_name,omitempty"`
	Recommendation string            `json:"recommendation,omitempty"`
	Field          string            `json:"field,omitempty"`
	Values         map[string]string `json:"values,omitempty"`
}
type Report struct {
	Snapshot    *provisioning.ServerSnapshot `json:"snapshot,omitempty"`
	OK          bool                         `json:"ok"`
	PackagePlan *provisioning.PackagePlan    `json:"package_plan,omitempty"`
	Checks      []Check                      `json:"checks"`
}

func (r Report) Failure() string {
	for _, c := range r.Checks {
		if c.Status == "error" {
			pairs := []string{}
			for key, value := range c.Values {
				pairs = append(pairs, "{"+key+"}", value)
			}
			replace := strings.NewReplacer(pairs...)
			if c.NodeName != "" {
				return replace.Replace(c.Title) + " (" + c.NodeName + "): " + replace.Replace(c.Detail)
			}
			return replace.Replace(c.Title) + ": " + replace.Replace(c.Detail)
		}
	}
	return ""
}

type Service struct {
	LookupHost     func(context.Context, string) ([]string, error)
	Store          Store
	PrepareNetwork func(context.Context, *operations.SettingsUpdate) (string, error)
	Inspect        func(context.Context, util.UUID, model.NodeType) error
	Run            func(context.Context, util.UUID, string) (string, error)
}

// CheckOperation rejects a cascade membership added between scheduling and
// execution unless every newly affected server belongs to this operation.
func (s Service) CheckOperation(ctx context.Context, p operations.SettingsUpdate, journal operations.OperationJournal) (string, error) {
	state, err := s.state(ctx)
	if err != nil {
		return "", err
	}
	for _, id := range state.RelatedNodes(p.NodeID) {
		if n, e := s.Store.GetNode(id); e == nil && n.Status == model.StatusMaintenance {
			continue
		}
		op, err := journal.ActiveOperation(ctx, id)
		if err != nil || op.ID != p.OperationID {
			return "Состав каскада изменился. Повторите проверку настроек", nil
		}
	}
	return s.Execute(ctx, p).Failure(), nil
}

func (s Service) Execute(ctx context.Context, p operations.SettingsUpdate) Report {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	r := Report{OK: true, Checks: []Check{}}
	add := func(id, title, name string, err error) {
		c := Check{ID: id, Title: title, NodeName: name, Status: "success"}
		if err != nil {
			c.Status = "error"
			c.Detail = diagnostics.Text(err.Error())
			c.Recommendation = advice(id)
			r.OK = false
		}
		r.Checks = append(r.Checks, c)
	}
	// Network preparation modifies only this private candidate, never persisted data.
	raw, err := json.Marshal(p)
	if err == nil {
		p = operations.SettingsUpdate{}
		err = json.Unmarshal(raw, &p)
	}
	if err != nil {
		add("candidate", "Параметры конфигурации", "", err)
		return r
	}
	if p.Network != nil && s.PrepareNetwork != nil {
		reason, e := s.PrepareNetwork(ctx, &p)
		if e == nil && reason != "" {
			e = errors.New(reason)
		}
		add("network", "Сетевые параметры", "", e)
	}
	state, err := s.state(ctx)
	if err != nil {
		add("cascade", "Совместимость с каскадом", "", err)
		return r
	}
	compatibilityErr := s.Compatibility(p, state)
	add("cascade", "Совместимость с каскадом", "", compatibilityErr)
	var overlap *subnetOverlap
	if errors.As(compatibilityErr, &overlap) {
		s.recommendSubnet(ctx, p, state, &r.Checks[len(r.Checks)-1])
	}
	ids := []util.UUID{p.NodeID}
	for _, id := range state.RelatedNodes(p.NodeID) {
		if id != p.NodeID {
			ids = append(ids, id)
		}
	}
	var current string
	for _, id := range ids {
		n, e := s.Store.GetNode(id)
		if e != nil {
			add("server", "Доступ к серверу", "", e)
			continue
		}
		// Ordinary edits use the existing management connection. Reading the live
		if n.Status == model.StatusMaintenance {
			r.Checks = append(r.Checks, Check{ID: "maintenance:" + id.String(), Title: "Связь с сервером", NodeName: n.Name, Status: "deferred", Detail: "Сервер на обслуживании. Удалённая проверка и применение выполнятся при возвращении в работу."})
			if id == p.NodeID {
				current = "{}"
			}
			continue
		}
		// Hysteria overlay needs SSH only for a server participating in a cascade.
		if s.Inspect != nil {
			e = s.Inspect(ctx, id, n.Type)
			add("management:"+id.String(), "Связь с сервером", n.Name, e)
			if e != nil {
				continue
			}
			if len(ids) == 1 {
				if id == p.NodeID {
					current = "{}"
				}
				continue
			}
		}
		script := "set -eu\n"
		switch n.Type {
		case model.NodeTypeNativeShoes:
			script += "command -v shoes >/dev/null\ntest -r /etc/shoes/config.yaml\n"
		case model.NodeTypeNativeHy2:
			script += "command -v hysteria >/dev/null\ncat /etc/hysteria/config.yaml\n"
			if id != p.NodeID {
				script += "systemctl is-active --quiet hysteria-server\n"
			}
		case model.NodeTypeNativeAmneziaWG:
			script += "command -v awg >/dev/null\nawg show awg0 >/dev/null\ntest -r /etc/amnezia/amneziawg/awg0.conf\n"
		case model.NodeTypeNativeMasque:
			script += "command -v laz-masque-server >/dev/null\ntest -r /etc/masque/masque.toml\n"
		default:
			e = errors.New("Неподдерживаемый тип VPN")
		}
		if e != nil {
			add("server", "Доступ к серверу", n.Name, e)
			continue
		}
		run := s.Run
		if run == nil {
			run = func(ctx context.Context, id util.UUID, script string) (string, error) {
				return provisioning.RunNodeScript(ctx, s.Store, id, script)
			}
		}
		readCtx, stop := context.WithTimeout(ctx, 10*time.Second)
		out, e := run(readCtx, id, script)
		stop()
		add("server:"+id.String(), "Доступ к серверу", n.Name, e)
		if id == p.NodeID && e == nil {
			current = out
		}
	}
	add("configuration", "Итоговая конфигурация", "", s.configuration(p, state, current))
	if p.Shoes != nil && p.PreviousShoes != nil && p.Shoes.EndpointHost != p.PreviousShoes.EndpointHost && p.AddressChange == nil && (p.Network == nil || p.Network.DDNS == nil) && util.PublicDomain(p.Shoes.EndpointHost) {
		instance, e := s.Store.GetActiveNodeInstance(p.NodeID)
		if e == nil {
			_, e = provisioning.CheckEndpointDomain(ctx, p.Shoes.EndpointHost, instance.Host, s.LookupHost)
		}
		add("domain", "Домен указывает на сервер", "", e)
	}
	s.ports(ctx, &r, p)
	return r
}

func (s Service) state(ctx context.Context) (cascade.State, error) {
	st, ok := s.Store.(cascade.Store)
	if !ok {
		return cascade.State{}, errors.New("Проверка каскада недоступна")
	}
	return st.CascadeState(ctx)
}

// Exit changes which invalidate existing clients require a coordinated switch.
// Independent settings remain editable; source routing is preserved by rendering.
func (s Service) Compatibility(p operations.SettingsUpdate, state cascade.State) error {
	for _, l := range state.Links {
		b, e := s.Store.GetNode(l.ExitNodeID)
		if e != nil {
			return e
		}
		if b.Type != model.NodeTypeNativeAmneziaWG {
			continue
		}
		exit, e := s.Store.GetAmneziaWGNodeConfig(b.ID)
		if e != nil {
			return e
		}
		if p.Amnezia != nil && p.NodeID == b.ID {
			exit = *p.Amnezia
		}
		for _, m := range state.Memberships {
			if m.LinkID != l.ID || (m.NodeID != p.NodeID && l.ExitNodeID != p.NodeID) {
				continue
			}
			source, e := s.Store.GetNode(m.NodeID)
			if e != nil {
				return e
			}
			var subnet string
			if source.Type == model.NodeTypeNativeAmneziaWG {
				c, e := s.Store.GetAmneziaWGNodeConfig(source.ID)
				if e != nil {
					return e
				}
				if p.Amnezia != nil && source.ID == p.NodeID {
					c = *p.Amnezia
				}
				subnet = c.ClientIPv4CIDR
			}
			if source.Type == model.NodeTypeNativeMasque {
				c, e := s.Store.GetMasqueNodeConfig(source.ID)
				if e != nil {
					return e
				}
				if p.Masque != nil && source.ID == p.NodeID {
					c = *p.Masque
				}
				cfg, e := masqueconfig.Decode([]byte(c.SettingsJSON))
				if e != nil {
					return e
				}
				if cfg.IP.Enabled {
					subnet = cfg.IP.IPv4Pool
				}
			}
			x, e1 := netip.ParsePrefix(subnet)
			y, e2 := netip.ParsePrefix(exit.ClientIPv4CIDR)
			if e1 == nil && e2 == nil && x.Overlaps(y) {
				return &subnetOverlap{source.Name, b.Name, subnet, exit.ClientIPv4CIDR}
			}
		}
	}
	return nil
}

type subnetOverlap struct{ source, exit, sourceSubnet, exitSubnet string }

func (e *subnetOverlap) Error() string {
	return fmt.Sprintf("Подсети исходного и выходного серверов пересекаются: %s (%s) и %s (%s)", e.sourceSubnet, e.source, e.exitSubnet, e.exit)
}

func (s Service) configuration(p operations.SettingsUpdate, state cascade.State, current string) error {
	if p.Shoes != nil {
		v, e := shoesconfig.Decode([]byte(p.Shoes.SettingsJSON))
		if e != nil {
			return e
		}
		if !util.PublicDomain(p.Shoes.EndpointHost) || int(v.Port) != p.Shoes.EndpointPort {
			return errors.New("invalid Shoes endpoint")
		}
		return nil
	}
	if p.Hysteria != nil {
		var values map[string]any
		if current == "" {
			return errors.New("Не удалось прочитать действующую конфигурацию")
		}
		if e := yaml.Unmarshal([]byte(current), &values); e != nil || values == nil {
			return errors.New("Не удалось прочитать действующую конфигурацию")
		}
		overlay, err := hyconfig.ReadCascade(values)
		if err != nil {
			return err
		}
		for _, m := range state.Memberships {
			n, _ := s.Store.GetNode(p.NodeID)
			if m.NodeID == p.NodeID && overlay == nil && n.Status != model.StatusMaintenance {
				return errors.New("В конфигурации сервера отсутствуют сохранённые правила каскада")
			}
		}
		if e := hyconfig.StripCascade(values); e != nil {
			return e
		}
		cfg, e := hysettings.Settings(*p.Hysteria)
		if e != nil {
			return e
		}
		values, e = hyweb.Runtime(cfg, values, p.Hysteria.EndpointHost, false)
		if e != nil {
			return e
		}
		jsonRaw, e := json.Marshal(values)
		if e != nil {
			return e
		}
		values = map[string]any{}
		if e = json.Unmarshal(jsonRaw, &values); e != nil {
			return e
		}
		raw, e := yaml.Marshal(values)
		if e != nil {
			return e
		}
		for _, m := range state.Memberships {
			if m.NodeID == p.NodeID {
				countries := map[string]bool{}
				for _, c := range provisioning.SupportedCountries() {
					countries[c] = true
				}
				_, e = hysettings.CascadeConfiguration(raw, m.Policy, countries)
				return e
			}
		}
		return nil
	}
	if p.Masque != nil {
		_, err := masqueconfig.Decode([]byte(p.Masque.SettingsJSON))
		return err
	}
	if p.Amnezia != nil {
		return nil
	} // Candidate validation uses the shared AWG validator before this service.
	return errors.New("В операции отсутствуют настройки VPN")
}
