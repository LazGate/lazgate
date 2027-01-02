package preflight

import (
	"context"
	"encoding/hex"
	"errors"
	"laz/internal/common/util"
	domain "laz/internal/server/agent/common/cascade"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/model"
	"strings"
	"time"
)

// CheckCascade plans in memory. In particular, it must not call Prepare, which
// reserves resources and writes remote backups for the actual operation.
func (s Service) CheckCascade(ctx context.Context, source, exit util.UUID, policy domain.Policy) Report {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	r := Report{OK: true, Checks: []Check{}}
	state, err := s.state(ctx)
	if err != nil {
		r.Add(Check{ID: "state", Title: "Сохранённые каскады", Recommendation: "Восстановите доступ к хранилищу сервиса и повторите проверку."}, err)
		return r
	}
	node, err := s.Store.GetNode(source)
	if err != nil {
		r.Add(Check{ID: "source", Title: "Входной сервер"}, err)
		return r
	}
	countries := map[string]bool{}
	for _, c := range provisioning.SupportedCountries() {
		countries[c] = true
	}
	normalized, err := domain.Normalize(policy, node.Type, countries)
	r.Add(Check{ID: "rules", Title: "Правила маршрутизации", Recommendation: "Исправьте указанное правило: для сети нужен IP или CIDR, для страны выберите значение из списка. Доменные правила доступны для Hysteria и Shoes."}, err)
	if err != nil {
		return r
	}
	ids := append([]util.UUID{source, exit}, state.RelatedNodes(source)...)
	ids = append(ids, state.RelatedNodes(exit)...)
	seen := map[util.UUID]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		n, e := s.Store.GetNode(id)
		c := Check{ID: "server:" + id.String(), Title: "Связь и идентификатор сервера", NodeName: n.Name, Recommendation: advice("server")}
		if e != nil {
			r.Add(c, e)
			continue
		}
		if n.Status == model.StatusMaintenance {
			c.Status = "deferred"
			c.Detail = "Сервер на обслуживании. Удалённая проверка и применение выполнятся при возвращении в работу."
			r.Checks = append(r.Checks, c)
			continue
		}
		if n.Status != model.StatusActive {
			r.Add(c, errors.New("Сервер должен быть активен или на обслуживании"))
			continue
		}
		run := s.Run
		if run == nil {
			run = func(ctx context.Context, id util.UUID, script string) (string, error) {
				return provisioning.RunNodeScript(ctx, s.Store, id, script)
			}
		}
		out, e := run(ctx, id, "set -eu\nif test -s /var/lib/lazgate-host/host-id; then cat /var/lib/lazgate-host/host-id; else cat /etc/machine-id; fi\n")
		identity := strings.TrimSpace(out)
		host, parseErr := util.Parse(identity)
		if e == nil && parseErr != nil {
			bytes, decodeErr := hex.DecodeString(identity)
			if decodeErr != nil || len(bytes) != 16 {
				e = errors.New("Не удалось прочитать идентификатор хоста")
			} else {
				host = (util.UUID{}).Derive("preflight:" + identity)
			}
		}
		r.Add(c, e)
		if e == nil {
			for i := range state.Nodes {
				if state.Nodes[i].ID == id {
					state.Nodes[i].HostID = host
				}
			}
		}
	}
	if !r.OK {
		return r
	}
	plan, err := state.Attach(source, exit, normalized, countries)
	if err == nil && node.Status == model.StatusMaintenance && plan.CreateLink {
		err = errors.New("Новый каскад требует проверки серверов. Верните сервер в работу")
	}
	r.Add(Check{ID: "topology", Title: "Топология и общий исходящий туннель", Recommendation: "Выберите совместимый выход на другом хосте без цикла. Для общего Amnezia-туннеля все каскады хоста должны использовать один выход."}, err)
	if err != nil {
		return r
	}
	// Validate the proposed topology, rather than only the previous membership.
	replaced := false
	for i, l := range state.Links {
		if l.ID == plan.Link.ID {
			state.Links[i] = plan.Link
			replaced = true
		}
	}
	if !replaced {
		state.Links = append(state.Links, plan.Link)
	}
	replaced = false
	for i, m := range state.Memberships {
		if m.NodeID == source {
			state.Memberships[i] = plan.Membership
			replaced = true
		}
	}
	if !replaced {
		state.Memberships = append(state.Memberships, plan.Membership)
	}
	r.Add(Check{ID: "subnets", Title: "Подсети участников каскада", Recommendation: "Измените пересекающиеся подсети в настройках указанных серверов. Выбранная сеть также не должна пересекаться с локальными сетями хоста."}, s.Compatibility(operations.SettingsUpdate{NodeID: source}, state))
	detail := "Соединение через туннель проверяется после применения. Предварительная проверка не создаёт туннель и не меняет маршруты."
	if node.Type == model.NodeTypeNativeShoes {
		detail = "После применения проверяется готовность службы Shoes. Для проверки самого туннеля нужен клиентский трафик через выход."
	}
	r.Checks = append(r.Checks, Check{ID: "tunnel-test", Title: "Работа нового туннеля", Status: "deferred", Detail: detail})
	return r
}
