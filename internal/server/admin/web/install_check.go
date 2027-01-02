package web

import (
	"context"
	"errors"
	"fmt"
	"laz/internal/common/hostfirewall"
	masqueconfig "laz/internal/common/protocol/masque/config"
	"net/http"
	"net/netip"
	"strings"

	"laz/internal/common/agentlayout"
	"laz/internal/common/firewall"
	awgconfig "laz/internal/common/protocol/amnezia/config"
	"laz/internal/common/util"
	"laz/internal/server/agent/amnezia"
	awgnative "laz/internal/server/agent/amnezia/native"
	"laz/internal/server/agent/hysteria"
	hynative "laz/internal/server/agent/hysteria/native"
	"laz/internal/server/agent/masque"
	masquenative "laz/internal/server/agent/masque/native"
	"laz/internal/server/agent/preflight"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/shoes"
	"laz/internal/server/common/ddns"
	"laz/internal/server/common/model"
)

func (a *App) installCheckBase(name, host, user, password string, port int) preflight.Installation {
	if port == 0 {
		port = 22
	}
	if user == "" {
		user = "root"
	}
	p := preflight.Installation{Name: name, SSH: provisioning.SSHConfig{Trust: a.store, Host: host, Port: port, User: user, Password: password}}
	p.Commands = []preflight.Command{
		{ID: "architecture", Title: "Архитектура процессора", Script: provisioning.ArchitectureCheck, Recommendation: "Для установки нужен сервер Linux amd64."},
		{ID: "privileges", Title: "Права для установки", Script: `test "$(id -u)" = 0`, Recommendation: "Укажите root с доступом по SSH. Для установки необходимы права root и работающий sudo."},
		{ID: "systemd", Title: "Система управления службами", Script: "test -d /run/systemd/system && command -v systemctl", Recommendation: "Используйте сервер с запущенным systemd. Обычный контейнер без systemd не подходит."},
		{ID: "tools", Title: "Необходимые системные команды", Script: "set -eu; for tool in ss ip; do command -v $tool || { echo $tool; exit 1; }; done", Recommendation: "Установите отсутствующие команды, указанные в причине, и повторите проверку."},
	}
	return p
}

func (a *App) requireInstallationEgress(requirements *preflight.FirewallRequirements) {
	target := strings.TrimSpace(a.agentGRPCTarget)
	if target == "" && a.publicBaseURL != "" {
		target = agentlayout.GRPCTargetFromURL(a.publicBaseURL)
	}
	if target != "" {
		requirements.Endpoints = append(requirements.Endpoints, hostfirewall.FirewallEndpoint{
			Address: target, Reason: "Agent management connection to the panel over gRPC",
		})
	}
	if a.agentDownloadBase != "" {
		requirements.DownloadURLs = append(requirements.DownloadURLs, a.agentDownloadBase)
	}
}

func (a *App) checkHysteriaInstallation(w http.ResponseWriter, r *http.Request, in hysteria.Hysteria2Request) {
	a.writeInstallationCheck(w, r, a.planHysteriaInstallation(in), in)
}

func (a *App) planHysteriaInstallation(in hysteria.Hysteria2Request) preflight.Installation {
	p := a.installCheckBase(in.NodeName, in.SSHHost, in.BootstrapUser, in.BootstrapPassword, in.SSHPort)
	p.EnableUFW = in.EnableUFW
	p.IPv6, p.DDNS, p.Certificate = in.OutgoingIPv6, in.DDNS, true
	p.Domain = in.InstallationDomain()
	p.Dependencies = append(p.Dependencies, provisioning.CertificateDependencies...)
	p.Commands = append(p.Commands, preflight.Command{ID: "artifacts", Title: "VPN and agent artifacts", Script: provisioning.ArtifactSources(hynative.ArtifactURL, hynative.ReleaseURL+"/hashes.txt", strings.TrimRight(a.agentDownloadBase, "/")+"/lazgate-hysteria-agent-linux-{arch}"), Recommendation: "Publish the matching agent files and check HTTPS access. The server requires curl."})
	listenPort := in.EffectiveListenPort()
	p.Ports = preflight.HysteriaPorts(in.Settings, listenPort)
	requirements := preflight.HysteriaFirewallRequirements(in.Settings, listenPort, in.MasqueradeURL)
	if in.EnableUFW {
		endpoint, endpointErr := hostfirewall.PanelHTTPEndpoint(a.publicBaseURL)
		if endpointErr == nil {
			requirements.Endpoints = append(requirements.Endpoints, endpoint)
		}

	}
	p.Firewall = &requirements
	validate := func(in hysteria.Hysteria2Request) error {
		return (hysteria.Hysteria2Command{Request: in, ServerURL: a.publicBaseURL, AgentGRPCTarget: a.agentGRPCTarget, AgentDownloadBase: a.agentDownloadBase}).Validate()
	}
	p.Validate = func() error { return validate(in) }
	p.ValidatePort = func(index int, port int) error {
		copy := in
		if index == 0 {
			copy.HysteriaPort = port
		}
		if in.Settings != nil {
			settings := preflight.HysteriaPort(*in.Settings, p.Ports[index].Field, port)
			copy.Settings = &settings
		}
		return validate(copy)
	}
	p.Commands = append(p.Commands,
		preflight.Command{ID: "existing", Title: "Отсутствие предыдущей установки Hysteria", Script: "! command -v hysteria && test ! -e /etc/hysteria/config.yaml && test ! -e /etc/lazgate-hysteria-agent && ! id lazgate-hysteria-agent", Recommendation: "На сервере обнаружена предыдущая установка. Используйте редактирование существующего сервера или другой чистый сервер; не удаляйте файлы действующего VPN."})
	a.requireInstallationEgress(p.Firewall)
	return p
}
func (a *App) checkAWGInstallation(w http.ResponseWriter, r *http.Request, in amnezia.AWGRequest) {
	a.writeInstallationCheck(w, r, a.planAWGInstallation(in), in)
}

func (a *App) planAWGInstallation(in amnezia.AWGRequest) preflight.Installation {
	p := a.installCheckBase(in.NodeName, in.SSHHost, in.BootstrapUser, in.BootstrapPassword, in.SSHPort)
	p.EnableUFW = in.EnableUFW
	p.IPv6, p.DDNS = in.OutgoingIPv6, in.DDNS
	p.Dependencies = append([]provisioning.Dependency{}, awgnative.Dependencies...)
	if in.AllowPackageUpgrade != nil && *in.AllowPackageUpgrade {
		filtered := p.Dependencies[:0]
		for _, dep := range p.Dependencies {
			if dep.Package != provisioning.RunningKernelHeaders {
				filtered = append(filtered, dep)
			}
		}
		p.Dependencies = filtered
	}
	// Input.Apply is the same full validator used by installation and editing.
	preview := func(in amnezia.AWGRequest) (model.AmneziaWGNodeConfig, error) {
		if err := in.OutgoingIPv6.Validate(); err != nil {
			return model.AmneziaWGNodeConfig{}, err
		}
		if err := model.ValidateName("node_name", in.NodeName); err != nil {
			return model.AmneziaWGNodeConfig{}, err
		}
		if in.Settings == nil {
			return model.AmneziaWGNodeConfig{}, errors.New("Укажите настройки AmneziaWG")
		}
		return in.Settings.Apply(model.AmneziaWGNodeConfig{ServerPrivateKey: "installer-generated", ServerPublicKey: "installer-generated", HeaderProtectionKey: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="})
	}
	config, initial := preview(in)
	p.NodeID = util.New()
	p.Validate = func() error { return initial }
	p.Subnet = config.ClientIPv4CIDR
	p.SubnetServer = true
	p.Ports = []preflight.Port{{Protocol: "udp", Number: config.ListenPort, Field: "endpoint_port"}}
	p.Firewall = &preflight.FirewallRequirements{Listeners: []preflight.FirewallListener{
		{Transport: firewall.UDP, Address: fmt.Sprintf(":%d", config.ListenPort), Reason: "AmneziaWG"},
	}, Flows: []firewall.Requirement{vpnForwardingRequirement(firewall.IPv4, "awg0", config.ClientIPv4CIDR)}}
	if initial == nil {
		var ip netip.Addr
		ip, initial = awgconfig.TunnelIPv6(p.NodeID, config.ServerIPv4)
		if initial == nil {
			pool := netip.PrefixFrom(ip, 64).Masked()
			p.Firewall.IPv6Flows = []firewall.Requirement{vpnForwardingRequirement(firewall.IPv6, "awg0", pool.String())}
		}
	}
	p.ValidatePort = func(_ int, port int) error {
		copy := *in.Settings
		copy.EndpointPort = port
		candidate := in
		candidate.Settings = &copy
		_, e := preview(candidate)
		return e
	}
	p.ValidateSubnet = func(prefix netip.Prefix) error {
		copy := *in.Settings
		copy.ServerIPv4 = prefix.Addr().Next().String()
		copy.Prefix = prefix.Bits()
		candidate := in
		candidate.Settings = &copy
		_, e := preview(candidate)
		return e
	}
	labels := map[string][2]string{

		"platform":  {"Операционная система AmneziaWG", "Используйте Ubuntu 24.04 или 26.04, amd64. Установка на другую систему не поддерживается."},
		"kernel":    {"Ядро Linux", "Обновите ядро до версии 6.7 или новее и перезагрузите сервер перед установкой."},
		"artifacts": {"AmneziaWG artifacts", "Check HTTPS access to the pinned Launchpad packages and kernel compatibility source; curl is required for this check."},
		"headers":   {"Заголовки текущего ядра", "Установите пакет linux-headers для запущенной версии ядра. Если пакет недоступен, используйте поддерживаемое ядро Ubuntu и перезагрузите сервер."},
		"dkms":      {"Пакет DKMS", "Включите стандартные репозитории Ubuntu и обновите индекс пакетов, чтобы пакет dkms был доступен."},
		"tools":     {"Команды установки AmneziaWG", "Установите отсутствующие команды, указанные в причине, и повторите проверку."},
		"firewalld": {"Совместимость firewalld", "Активный firewalld не поддерживается установщиком. Сохраните действующую защиту: используйте другой сервер или заранее подготовьте совместимые правила firewall."},
		"nft":       {"Совместимость таблиц nftables", "Обнаружены сторонние таблицы nftables. Используйте чистый сервер либо согласуйте правила с поддерживаемым firewall. Не удаляйте таблицы работающих служб."},
		"existing":  {"Отсутствие предыдущей установки AmneziaWG", "На сервере обнаружена предыдущая установка. Используйте редактирование существующего сервера или другой чистый сервер; не удаляйте файлы действующего VPN."},
	}
	for _, check := range awgnative.InstallationChecks(awgnative.InterfaceOptions{ListenPort: config.ListenPort, Subnet: config.ClientIPv4CIDR}) {
		if in.AllowPackageUpgrade != nil && *in.AllowPackageUpgrade && (check.ID == "kernel" || check.ID == "headers") {
			continue
		}
		if label, ok := labels[check.ID]; ok {
			observed := ""
			if check.ID == "platform" {
				observed = ". /etc/os-release; printf '%s %s %s\\n' \"$ID\" \"$VERSION_ID\" \"$(uname -m)\"\n"
			}
			if check.ID == "kernel" || check.ID == "headers" {
				observed = "uname -r\n"
			}
			p.Commands = append(p.Commands, preflight.Command{ID: "awg:" + check.ID, Title: label[0], Script: "set -eu\n" + observed + check.Script, Recommendation: label[1]})
		}
	}
	a.requireInstallationEgress(p.Firewall)
	return p
}
func (a *App) checkMasqueInstallation(w http.ResponseWriter, r *http.Request, in masque.InstallRequest) {
	a.writeInstallationCheck(w, r, a.planMasqueInstallation(in), in)
}

func (a *App) planMasqueInstallation(in masque.InstallRequest) preflight.Installation {
	p := a.installCheckBase(in.NodeName, in.SSHHost, in.BootstrapUser, in.BootstrapPassword, in.SSHPort)
	p.EnableUFW = in.EnableUFW
	p.IPv6, p.DDNS, p.Certificate = in.OutgoingIPv6, in.DDNS, true
	p.Dependencies = masquenative.Dependencies
	p.Commands = append(p.Commands, preflight.Command{ID: "artifacts", Title: "VPN and agent artifacts", Script: provisioning.ArtifactSources("https://github.com/ro-gri/laz-masque-server/releases/download/"+masquenative.Release+"/laz-masque-server-"+masquenative.Release+"-linux-{machine}.tar.gz", strings.TrimRight(a.agentDownloadBase, "/")+"/lazgate-masque-agent-linux-{arch}"), Recommendation: "Check HTTPS access to the required MASQUE and agent release files. The server requires curl."})
	p.Validate = func() error { return in.Validate() }
	p.Firewall = &preflight.FirewallRequirements{Listeners: []preflight.FirewallListener{
		{Transport: firewall.TCP, Address: ":80", Reason: "HTTP-01 ACME"},
	}}
	if in.Settings.TCP.Enabled {
		p.Firewall.ProxyTransports = append(p.Firewall.ProxyTransports, firewall.TCP)
	}
	if in.Settings.UDP.Enabled {
		p.Firewall.ProxyTransports = append(p.Firewall.ProxyTransports, firewall.UDP)
	}
	for i, l := range in.Settings.Listeners {
		proto := "tcp"
		if l.Transport == "http3" {
			proto = "udp"
		}
		p.Firewall.Listeners = append(p.Firewall.Listeners, preflight.FirewallListener{
			Transport: firewall.Transport(proto), Address: fmt.Sprintf(":%d", l.Port), Reason: "listener MASQUE",
		})
		p.Ports = append(p.Ports, preflight.Port{Protocol: proto, Number: l.Port, Field: fmt.Sprintf("settings.listeners.%d.port", i)})
	}
	p.ValidatePort = func(index, port int) error {
		copy := in
		copy.Settings.Listeners = append(copy.Settings.Listeners[:0:0], in.Settings.Listeners...)
		copy.Settings.Listeners[index].Port = port
		return copy.Validate()
	}
	if in.Settings.IP.Enabled {
		p.Subnet = in.Settings.IP.IPv4Pool
		p.Firewall.Flows = append(p.Firewall.Flows, vpnForwardingRequirement(firewall.IPv4, "masque0", p.Subnet))
		p.Firewall.IPv6Flows = []firewall.Requirement{vpnForwardingRequirement(firewall.IPv6, "masque0", in.Settings.IP.IPv6Pool)}
	}
	p.ValidateSubnet = func(prefix netip.Prefix) error {
		copy := in
		copy.Settings.IP.IPv4Pool = prefix.String()
		return copy.Validate()
	}
	p.Commands = append(p.Commands,
		preflight.Command{ID: "masque-system", Title: "Системные зависимости MASQUE", Script: masquenative.SystemRequirements, Recommendation: "Для MASQUE нужны apt-get, sudo, curl, ss и работающий systemd. Установите отсутствующие команды или выберите совместимую систему."},
		preflight.Command{ID: "masque-existing", Title: "Отсутствие предыдущей установки MASQUE", Script: masquenative.ExistingInstallationCheck, Recommendation: "На сервере обнаружена предыдущая установка. Используйте редактирование существующего сервера или другой чистый сервер; не удаляйте файлы действующего VPN."})
	a.requireInstallationEgress(p.Firewall)
	return p
}

func vpnForwardingRequirement(family firewall.Family, device, cidr string) firewall.Requirement {
	prefix, _ := netip.ParsePrefix(cidr)
	return firewall.Requirement{
		Flow:   firewall.Flow{Family: family, Direction: firewall.Routed, Input: device, Source: prefix},
		Reason: "транзит VPN",
	}
}

func (a *App) writeInstallationCheck(w http.ResponseWriter, r *http.Request, p preflight.Installation, input any) {
	// Conservatively exclude every saved VPN subnet from numeric suggestions,
	// including maintained servers whose routes are absent from the live host.
	for _, n := range a.store.ListNodes() {
		if n.Status == model.StatusDeleted {
			continue
		}
		var subnet string
		var err error
		switch n.Type {
		case model.NodeTypeNativeAmneziaWG:
			c, e := a.store.GetAmneziaWGNodeConfig(n.ID)
			err = e
			subnet = c.ClientIPv4CIDR
		case model.NodeTypeNativeMasque:
			c, e := a.store.GetMasqueNodeConfig(n.ID)
			err = e
			if e == nil {
				cfg, e := masqueconfig.Decode([]byte(c.SettingsJSON))
				err = e
				if cfg.IP.Enabled {
					subnet = cfg.IP.IPv4Pool
				}
			}
		}
		if err != nil {
			p.ValidateSubnet = nil
			continue
		}
		if subnet != "" {
			network, e := netip.ParsePrefix(subnet)
			if e != nil {
				p.ValidateSubnet = nil
			} else {
				p.SuggestionNetworks = append(p.SuggestionNetworks, network)
			}
		}
	}
	report := preflight.CheckInstallation(r.Context(), p, nil)
	if report.OK && p.DDNS != nil {
		resolved := *p.DDNS
		ctx := r.Context()
		if report.Snapshot != nil {
			ctx = provisioning.WithServerSnapshot(ctx, *report.Snapshot)
		}
		err := provisioning.ResolveDDNSAddresses(ctx, &resolved, func(context.Context, string) (string, error) {
			return "", errors.New("DDNS: повторите определение адресов сервера")
		})
		if err == nil {
			err = a.networkDNS().CheckPreview(ctx, &resolved, p.SSH.Host)
		}
		recommendation := "Обновите просмотр имени и подтвердите план изменений адресов."
		if errors.Is(err, ddns.ErrInstallationNameReserved) {
			recommendation = "Проверьте, какой установке принадлежит имя, или выберите другое имя."
		}
		report.Add(preflight.Check{ID: "ddns-plan", Title: "План DNS", Recommendation: recommendation}, err)
	}
	a.saveInstallationCheck(w, r, report, input)
}

func (a *App) checkShoesInstallation(w http.ResponseWriter, r *http.Request, in shoes.InstallRequest) {
	a.writeInstallationCheck(w, r, a.planShoesInstallation(in), in)
}
func (a *App) planShoesInstallation(in shoes.InstallRequest) preflight.Installation {
	p := a.installCheckBase(in.NodeName, in.SSHHost, in.BootstrapUser, in.BootstrapPassword, in.SSHPort)
	p.EnableUFW = in.EnableUFW
	p.IPv6, p.DDNS, p.Certificate = in.OutgoingIPv6, in.DDNS, true
	p.Domain = in.InstallationDomain()
	p.Dependencies = shoes.Dependencies
	base := ""
	if a.shoesInstall != nil {
		base = a.shoesInstall.ReleaseBase
	}
	p.Validate = func() error {
		if err := in.Validate(); err != nil {
			return err
		}
		return shoes.ValidateSource(base)
	}
	p.Commands = append(p.Commands, preflight.Command{ID: "shoes-existing", Title: "Shoes", Script: shoes.ExistingInstallationCheck, Recommendation: "Check for an existing Shoes installation."})
	if shoes.ValidateSource(base) == nil {
		p.Commands = append(p.Commands, preflight.Command{ID: "artifacts", Title: "VPN and agent artifacts", Script: shoes.ArtifactCheck(base, a.agentDownloadBase), Recommendation: "Check access to Shoes and agent release files."})
	}
	p.Ports = preflight.ShoesPorts(in.Settings, false)
	p.ValidatePort = func(index, port int) error {
		v := in
		var err error
		v.Settings, err = preflight.ShoesPort(in.Settings, p.Ports[index].Field, port)
		if err != nil {
			return err
		}
		return v.Validate()
	}
	p.Firewall = &preflight.FirewallRequirements{Listeners: []preflight.FirewallListener{{Transport: firewall.TCP, Address: ":80", Reason: "HTTP-01 ACME"}, {Transport: firewall.UDP, Address: fmt.Sprintf(":%d", in.Settings.Port), Reason: "Shoes"}}, ProxyTransports: []firewall.Transport{firewall.TCP}}
	if in.Settings.UDP {
		p.Firewall.ProxyTransports = append(p.Firewall.ProxyTransports, firewall.UDP)
	}
	if web := in.Settings.Web; web != nil {
		if web.Mode == "auto" {
			p.StandaloneHTTPS = true
			p.Firewall.Listeners = append(p.Firewall.Listeners, preflight.FirewallListener{Transport: firewall.TCP, Address: ":443", Reason: "HTTPS"})
		}
		if web.Mode == "manual" {
			for _, addr := range []string{web.HTTP, web.HTTPS} {
				if addr != "" {
					p.Firewall.Listeners = append(p.Firewall.Listeners, preflight.FirewallListener{Transport: firewall.TCP, Address: addr, Reason: "Shoes HTTP"})
				}
			}
		}
	}
	a.requireInstallationEgress(p.Firewall)
	return p
}
