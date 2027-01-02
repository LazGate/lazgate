package operations

import (
	"laz/internal/common/queue"
	"strings"
	"time"
)

const (
	SettingsStepLifetime = 48 * time.Hour
	AuthRefreshLifetime  = 15 * time.Minute
	RestartLifetime      = time.Hour
	HysteriaStepLifetime = 30 * time.Minute
	AWGOperationLifetime = 26 * time.Hour
	AWGQueueLifetime     = AWGOperationLifetime + 5*time.Minute
)

// ExpirationPolicy is shared by the worker and transactional completion/cleanup.
func ExpirationPolicy() queue.ExpirationPolicy {
	lifetimes := map[string]time.Duration{
		FinishOperationMarker: 365 * 24 * time.Hour, InstallFirewall: 13 * time.Hour, InstallSystem: 13 * time.Hour,
		ReleaseAdmission: 365 * 24 * time.Hour, ReleaseNotStarted: time.Hour, ReleaseResume: 3 * time.Hour, ReleaseFirewall: 3 * time.Hour, ReleaseLaunch: 3 * time.Hour, ReleaseObserve: 365 * 24 * time.Hour, ReleaseConfirm: 365 * 24 * time.Hour, ReleaseAck: 365 * 24 * time.Hour,
		"hysteria.install.certificate": 48 * time.Hour,
		"masque.install.certificate":   48 * time.Hour,
		SettingsCheck:                  SettingsStepLifetime,
		ApplyAgentSettings:             AgentSettingsCommandLifetime,
		SettingsApply:                  SettingsStepLifetime, SettingsPublish: SettingsStepLifetime, SettingsRollback: SettingsStepLifetime,
		TypeNodeAuthRefresh: AuthRefreshLifetime, RestartVPN: RestartLifetime,
	}
	for _, step := range append(append([]string{}, CascadeSteps...), CascadeReinstallSteps...) {
		lifetimes[step] = SettingsStepLifetime
	}
	for _, step := range SettingsSteps {
		lifetimes[step] = SettingsStepLifetime
	}
	for _, step := range ResumeSteps {
		lifetimes[step] = SettingsStepLifetime
	}
	for _, step := range []string{"addresses", "dns", "dns_wait", "connect", "check_system", "create_user", "install_or_detect", "ufw_certificate", "ufw_rules", "write_config", "install_agent", "start_service", "verify", "register_node", "wait_agent", "done"} {
		lifetimes["hysteria.install."+step] = HysteriaStepLifetime
	}
	for _, step := range []string{SettingsNetwork, SettingsDNS, SettingsDNSWait, SettingsCleanup} {
		lifetimes[step] = SettingsStepLifetime
	}
	lifetimes["hysteria.uninstall.cleanup"] = HysteriaStepLifetime
	lifetimes["vpn.cleanup.adopt"] = HysteriaStepLifetime
	for _, step := range []string{"addresses", "dns", "dns_wait", "prepare", "launch", "poll", "ufw_rules", "handoff", "register", "agent", "verify", "wait_agent", "apply_settings", "done"} {
		lifetimes["awg.install."+step] = AWGQueueLifetime
	}
	lifetimes["hysteria.install.install_or_detect"] = 6*time.Hour + 5*time.Minute
	for _, step := range []string{"bootstrap", "addresses", "dns", "binary", "dns_wait", "ufw_rules", "config", "register", "agent", "start", "wait_agent", "certificate", "verify", "linux"} {
		lifetimes["shoes.install."+step] = HysteriaStepLifetime
	}
	lifetimes["masque.install.binary"] = 6*time.Hour + 5*time.Minute
	for typ, lifetime := range lifetimes {
		if !strings.HasPrefix(typ, ReinstallPrefix) && (IsInstallPreparation(typ) || strings.Contains(typ, ".install.")) {
			lifetimes[ReinstallPrefix+typ] = lifetime
		}
	}
	for _, typ := range []string{ReinstallAccess, ReinstallCleanup, ReinstallVerify, ReinstallCascadePrepare, ReinstallCascadeApply} {
		lifetimes[typ] = SettingsStepLifetime
	}
	return queue.ExpirationPolicy{Lifetimes: lifetimes, DefaultLifetime: time.Hour}
}
