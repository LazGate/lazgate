package preflight

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"laz/internal/common/managedweb"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/ddns"
)

type Port struct {
	Protocol string
	Number   int
	Field    string
}
type Command struct{ ID, Title, Script, Recommendation string }
type Installation struct {
	EnableUFW          bool
	SSH                provisioning.SSHConfig
	Name               string
	NodeID             util.UUID
	Ports              []Port
	AllowedPorts       map[string]map[int]bool
	Subnet             string
	SubnetServer       bool
	SuggestionNetworks []netip.Prefix
	IPv6               provisioning.OutgoingIPv6Mode
	DDNS               *ddns.Installation
	Domain             string
	LookupHost         func(context.Context, string) ([]string, error)
	Certificate        bool
	Dependencies       []provisioning.Dependency
	Commands           []Command
	Firewall           *FirewallRequirements
	Validate           func() error
	ValidatePort       func(int, int) error
	ValidateSubnet     func(netip.Prefix) error
}

// Installation checks never create users, files, DNS records or queue messages.
// SSH credentials live only for this HTTP request.
func CheckInstallation(ctx context.Context, p Installation, run func(context.Context, string) (string, error)) (r Report) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	r = Report{OK: true, Checks: []Check{}}
	observed := time.Now().UTC()
	observations := []provisioning.ServerFact{}
	observe := func(id, source string, value any, err error) {
		status := provisioning.FactConfirmed
		if err != nil {
			status = provisioning.FactUnavailable
			value = nil
		}
		raw, _ := json.Marshal(value)
		observations = append(observations, provisioning.ServerFact{ID: id, Source: source, Value: raw, Status: status, ObservedAt: time.Now().UTC()})
	}
	defer func() {
		snapshot := provisioning.ServerSnapshot{Host: p.SSH.Host, Port: p.SSH.Port, User: p.SSH.User, NodeID: p.NodeID, ObservedAt: observed, Facts: observations}
		seen := map[string]bool{}
		for _, check := range r.Checks {
			status := provisioning.FactUnavailable
			switch check.Status {
			case "success":
				status = provisioning.FactConfirmed
			case "planned":
				status = provisioning.FactAbsent
			case "error":
				status = provisioning.FactError
			}
			value, _ := json.Marshal(check)
			snapshot.Facts = append(snapshot.Facts, provisioning.ServerFact{ID: check.ID, Status: status, ObservedAt: observed, Source: "Panel preflight / SSH", Value: value})
			seen[check.ID] = true
		}
		for _, command := range p.Commands {
			if !seen[command.ID] {
				snapshot.Facts = append(snapshot.Facts, provisioning.ServerFact{ID: command.ID, Status: provisioning.FactUnavailable, ObservedAt: observed, Source: "SSH check did not run"})
			}
		}
		if r.PackagePlan != nil {
			value, _ := json.Marshal(r.PackagePlan.Platform)
			status := provisioning.FactConfirmed
			if r.PackagePlan.Platform.OS == "" {
				status = provisioning.FactUnavailable
			}
			snapshot.Facts = append(snapshot.Facts, provisioning.ServerFact{ID: "platform", Status: status, ObservedAt: observed, Source: "SSH /etc/os-release and uname", Value: value})
		}
		r.Snapshot = &snapshot
	}()
	add := func(c Check, e error) { r.Add(c, e, p.SSH.Password) }
	var err error
	if p.Validate != nil {
		err = p.Validate()
	}
	add(Check{ID: "configuration", Title: "Параметры конфигурации", Recommendation: advice("configuration")}, err)
	valid := err == nil
	if valid && p.Domain != "" && p.DDNS == nil {
		lookup := p.LookupHost
		if lookup == nil {
			lookup = net.DefaultResolver.LookupHost
		}
		addresses, dnsErr := lookup(ctx, p.Domain)
		if dnsErr == nil {
			target := net.ParseIP(p.SSH.Host)
			matches := false
			for _, address := range addresses {
				if target != nil && target.Equal(net.ParseIP(address)) {
					matches = true
				}
			}
			if !matches {
				dnsErr = fmt.Errorf("public domain resolves to %s, not %s", strings.Join(addresses, ", "), p.SSH.Host)
			}
		}
		add(Check{ID: "domain", Title: "Домен указывает на сервер", Recommendation: "Настройте DNS домена на IP сервера и повторите проверку перед установкой."}, dnsErr)
		observe("domain_addresses", "Panel DNS resolver", addresses, dnsErr)
		if dnsErr != nil {
			return r
		}
	}
	if run == nil {
		_, e := provisioning.NormalizeServerIP(p.SSH.Host)
		if e == nil && (p.SSH.Port < 1 || p.SSH.Port > 65535 || strings.TrimSpace(p.SSH.User) == "" || p.SSH.Password == "") {
			e = errors.New("Укажите корректный SSH-порт, пользователя и пароль")
		}
		if e != nil {
			add(Check{ID: "ssh", Title: "SSH: адрес, ключ сервера и учётные данные", Recommendation: advice("configuration")}, e)
			return r
		}
		conn, e := provisioning.DialSSH(ctx, p.SSH)
		add(Check{ID: "ssh", Title: "SSH: адрес, ключ сервера и учётные данные", Recommendation: sshAdvice(e)}, e)
		if e != nil {
			return r
		}
		defer conn.Close()
		run = func(ctx context.Context, script string) (string, error) {
			return provisioning.RunSSH(ctx, conn, script)
		}
	}
	plan, packageErr := provisioning.PlanPackages(ctx, run, append(append([]provisioning.Dependency{}, provisioning.BaseDependencies...), p.Dependencies...))
	r.PackagePlan = &plan
	add(Check{ID: "packages", Title: "Package index and dependencies"}, packageErr)
	if packageErr != nil {
		return r
	}
	for _, name := range plan.Missing {
		r.Checks = append(r.Checks, Check{ID: "package:" + name, Title: name, Status: "planned", Detail: "Will be installed"})
	}
	for _, c := range p.Commands {
		isUFW := c.ID == "ufw" || c.ID == "awg:ufw"
		commandContext := ctx
		if isUFW {
			commandContext = provisioning.ObservationContext(ctx)
		}
		out, e := run(commandContext, c.Script)
		if ctx.Err() != nil {
			add(Check{ID: c.ID, Title: c.Title, Recommendation: "Проверка не завершилась вовремя. Восстановите стабильную SSH-связь и повторите проверку; остальные пункты ещё не проверены."}, ctx.Err())
			return r
		}
		if e != nil && strings.TrimSpace(out) != "" {
			if len(out) > 2048 {
				out = out[:2048]
			}
			e = fmt.Errorf("%s: %w", strings.TrimSpace(out), e)
		}
		check := Check{ID: c.ID, Title: c.Title, Recommendation: c.Recommendation}
		if e == nil && isUFW {
			switch strings.TrimSpace(out) {
			case "UFW: absent":
				check.Detail = "UFW отсутствует"
			case "UFW: inactive":
				check.Detail = "UFW выключен"
			case "UFW: active":
				check.Detail = "UFW активен. Доступность VPN через firewall не проверялась."
			default:
				e = errors.New("Не удалось определить состояние UFW")
			}
		}
		add(check, e)
	}
	occupied, portsKnown := checkPorts(ctx, &r, p, run, valid)
	if portsKnown {
		observe("listener_inventory", "SSH ss", occupied, nil)
	}
	if ctx.Err() != nil {
		return r
	}
	if p.Subnet != "" {
		out, e := run(ctx, "ip -j -4 route show table all")
		var routes []struct {
			Dst string `json:"dst"`
		}
		if e == nil {
			e = json.Unmarshal([]byte(out), &routes)
		}
		observe("route_inventory", "SSH ip -j -4 route show table all", routes, e)
		blocked := []netip.Prefix{}
		if e == nil {
			for _, v := range routes {
				if v.Dst == "default" || v.Dst == "" {
					continue
				}
				n, parseErr := netip.ParsePrefix(v.Dst)
				if parseErr != nil {
					if a, x := netip.ParseAddr(v.Dst); x == nil {
						n = netip.PrefixFrom(a, a.BitLen())
					} else {
						e = parseErr
						break
					}
				}
				if n.Bits() > 0 {
					blocked = append(blocked, n)
				}
			}
		}
		add(Check{ID: "routes", Title: "Чтение сетей и маршрутов сервера", Recommendation: "Установите iproute2 и восстановите чтение таблиц маршрутизации. Без этих данных нельзя безопасно рекомендовать подсеть."}, e)
		if e == nil {
			network, parseErr := netip.ParsePrefix(p.Subnet)
			c := Check{ID: "subnet", Title: "Подсеть VPN", Field: "subnet", Recommendation: "Выберите подсеть, не пересекающуюся с сетями сервера. После изменения повторите все проверки."}
			conflict := parseErr
			conflictingNetwork := ""
			if conflict == nil {
				for _, b := range blocked {
					if b.Overlaps(network) {
						conflict = fmt.Errorf("%s / %s", network, b)
						conflictingNetwork = b.String()
						break
					}
				}
			}
			if conflict != nil && valid && p.ValidateSubnet != nil {
				if candidate, ok := SuggestSubnet(network.Bits(), append(blocked, p.SuggestionNetworks...), p.ValidateSubnet); ok {
					c.Recommendation = "Укажите подсеть {subnet}. Вариант проверен по текущей конфигурации и известным сетям. После изменения повторите проверку."
					if p.SubnetServer {
						c.Recommendation = "Укажите подсеть {subnet} и адрес сервера {address}. Вариант проверен по текущей конфигурации и известным сетям. После изменения повторите проверку."
					}
					c.Values = map[string]string{"subnet": candidate.String(), "address": candidate.Addr().Next().String()}
				}
			}
			if conflictingNetwork != "" {
				if c.Values == nil {
					c.Values = map[string]string{}
				}
				c.Values["current"] = network.String()
				c.Values["conflict"] = conflictingNetwork
				c.Detail = "Подсеть VPN {current} пересекается с сетью сервера {conflict}."
				c.Status = "error"
				r.OK = false
				r.Checks = append(r.Checks, c)
			} else {
				add(c, conflict)
			}
		}
	}
	if p.Certificate {
		out, e := run(ctx, managedweb.ProbeScript)
		shared := false
		if e == nil {
			shared, e = managedweb.ParseProbe(out)
		}
		if shared && e == nil && p.Firewall != nil && len(p.Firewall.SharedListeners) > 0 {
			requirements := *p.Firewall
			requirements.Listeners = append(append([]FirewallListener(nil), requirements.Listeners...), requirements.SharedListeners...)
			p.Firewall = &requirements
		}
		add(Check{ID: "web", Title: "Совместимость HTTP и выпуска сертификата", Recommendation: "Освободите TCP 80 для выпуска сертификата или восстановите управляемую конфигурацию веб-сервера сервиса."}, e)
		if e == nil && !shared && portsKnown {
			if _, taken := occupied["tcp"][80]; taken {
				add(Check{ID: "acme", Title: "TCP 80 для выпуска сертификата", Recommendation: "TCP 80 занят сторонней службой. Освободите порт или настройте поддерживаемый совместный веб-сервер перед установкой."}, errors.New("TCP 80"))
			}
		}
		r.Checks = append(r.Checks, Check{ID: "certificate", Title: "Выпуск сертификата и внешняя доступность", Status: "deferred", Detail: "Сертификат и доступность VPN проверяются во время установки. Проверка портов здесь не проверяет firewall провайдера."})
	}
	if p.DDNS != nil {
		copy := *p.DDNS
		e := provisioning.ResolveDDNSAddresses(ctx, &copy, run)
		observe("resolved_ddns", "SSH ip -j address show scope global", copy, e)
		add(Check{ID: "addresses", Title: "Публичные IP-адреса для DDNS", Recommendation: "Укажите доступный публичный IPv4 или IPv6 вручную либо выберите только поддерживаемое сервером семейство IP."}, e)
	}
	enabled, e := provisioning.DetectOutgoingIPv6(ctx, p.IPv6, run)
	observe("outgoing_ipv6", "SSH address, route and connectivity probe", struct {
		Mode    provisioning.OutgoingIPv6Mode
		Enabled bool
	}{p.IPv6, enabled}, e)
	c := Check{ID: "ipv6", Title: "Исходящий IPv6", Recommendation: "Проверьте IPv6-адрес и маршрут на сервере либо отключите исходящий IPv6. Это не меняет адрес подключения к VPN."}
	if e == nil {
		if enabled {
			c.Detail = "Исходящий IPv6 разрешён."
		} else {
			c.Detail = "Исходящий IPv6 не будет включён. IPv4 остаётся доступен."
		}
	}
	add(c, e)
	if valid && p.Firewall != nil && ctx.Err() == nil {
		checkUFW(ctx, &r, p, enabled && e == nil, run, observe)
	}
	return r
}

func checkPorts(ctx context.Context, r *Report, p Installation, run func(context.Context, string) (string, error), valid bool) (map[string]map[int]string, bool) {
	add := func(c Check, e error) { r.Add(c, e, p.SSH.Password) }
	occupied := map[string]map[int]string{"tcp": {}, "udp": {}}
	portsKnown := true
	for _, proto := range []string{"tcp", "udp"} {
		flag := "-ltnp"
		if proto == "udp" {
			flag = "-lunp"
		}
		out, e := run(ctx, "ss -H "+flag)
		if e == nil {
			e = parseListeners(out, occupied[proto])
		}
		if e != nil {
			portsKnown = false
		}
		add(Check{ID: "listeners:" + proto, Title: "Чтение занятых портов {protocol}", Values: map[string]string{"protocol": strings.ToUpper(proto)}, Recommendation: "Установите iproute2 и проверьте права на чтение списка слушающих портов."}, e)
	}
	reserved := map[int]bool{p.SSH.Port: true, 80: true, 443: true, 25413: true, 28265: true}
	for _, v := range p.Ports {
		reserved[v.Number] = true
	}
	for i, v := range p.Ports {
		c := Check{ID: fmt.Sprintf("port:%d", i), Title: "Порт {protocol} {port}", Field: v.Field, Values: map[string]string{"protocol": strings.ToUpper(v.Protocol), "port": strconv.Itoa(v.Number)}}
		if !portsKnown {
			c.Status = "deferred"
			c.Detail = "Не проверено: не удалось прочитать занятые порты."
			r.Checks = append(r.Checks, c)
			continue
		}
		owner, taken := occupied[v.Protocol][v.Number]
		if p.AllowedPorts[v.Protocol][v.Number] {
			taken = false
		}
		duplicate := false
		for j, other := range p.Ports {
			if i != j && other.Protocol == v.Protocol && other.Number == v.Number {
				duplicate = true
			}
		}
		if taken || duplicate {
			c.Recommendation = "Измените порт в настройках или освободите его, если занимающая его служба больше не нужна. Не останавливайте незнакомую службу."
			if valid && p.ValidatePort != nil {
				for port := 1024; port <= 65535; port++ {
					if reserved[port] {
						continue
					}
					if _, used := occupied[v.Protocol][port]; used {
						continue
					}
					if p.ValidatePort(i, port) != nil {
						continue
					}
					c.Values["suggested"] = strconv.Itoa(port)
					c.Recommendation = "Можно указать порт {suggested}: он свободен на сервере и совместим с текущими настройками. Разрешите входящий {protocol} на этот порт в firewall сервера и провайдера. Внешняя доступность этим тестом не проверяется."
					break
				}
			}
			c.Detail = "Порт занят: {owner}"
			c.Values["owner"] = owner
			if duplicate {
				c.Detail = "Несколько слушателей используют один порт и протокол."
			}
			c.Status = "error"
			r.OK = false
			r.Checks = append(r.Checks, c)
		} else {
			add(c, nil)
		}
	}
	return occupied, portsKnown
}

func parseListeners(out string, ports map[int]string) error {
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 5 {
			return errors.New("unrecognized ss output")
		}
		_, p, e := net.SplitHostPort(f[3])
		if e != nil {
			return e
		}
		n, e := strconv.Atoi(p)
		if e != nil {
			return e
		}
		ports[n] = strings.Join(f[3:], " ")
	}
	return nil
}

// Suggestions must pass the full candidate validator, not just the failing rule.
func SuggestSubnet(bits int, blocked []netip.Prefix, validate func(netip.Prefix) error) (netip.Prefix, bool) {
	if bits < 16 || bits > 30 || validate == nil {
		return netip.Prefix{}, false
	}
	for _, space := range []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"} {
		pool := netip.MustParsePrefix(space)
		attempts := 0
		for address := pool.Addr(); pool.Contains(address) && attempts < 4096; attempts++ {
			candidate := netip.PrefixFrom(address, bits).Masked()
			overlap := false
			for _, b := range blocked {
				if b.Overlaps(candidate) {
					overlap = true
					break
				}
			}
			if !overlap && validate(candidate) == nil {
				return candidate, true
			}
			// Advance by a whole candidate subnet, bounded by the private address pool.
			b := address.As4()
			n := uint64(b[0])<<24 | uint64(b[1])<<16 | uint64(b[2])<<8 | uint64(b[3])
			n += 1 << uint(32-bits)
			if n > 0xffffffff {
				break
			}
			address = netip.AddrFrom4([4]byte{byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n)})
		}
	}
	return netip.Prefix{}, false
}
