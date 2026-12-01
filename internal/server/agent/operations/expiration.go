package operations

import (
	"laz/internal/common/queue"
	"time"
)

const (
	SettingsStepLifetime = 48 * time.Hour
	AuthRefreshLifetime  = 15 * time.Minute
	RestartLifetime      = time.Hour
	HysteriaStepLifetime = 30 * time.Minute
	AWGOperationLifetime = 90 * time.Minute
	AWGQueueLifetime     = AWGOperationLifetime + 5*time.Minute
)

// ExpirationPolicy is shared by the worker and transactional completion/cleanup.
func ExpirationPolicy() queue.ExpirationPolicy {
	lifetimes := map[string]time.Duration{
		InstallSystem:                  6 * time.Hour,
		"hysteria.install.certificate": 48 * time.Hour,
		"masque.install.certificate":   48 * time.Hour,
		SettingsCheck:                  SettingsStepLifetime,
		ApplyAgentSettings:             AgentSettingsCommandLifetime,
		SettingsApply:                  SettingsStepLifetime, SettingsPublish: SettingsStepLifetime, SettingsRollback: SettingsStepLifetime,
		TypeNodeAuthRefresh: AuthRefreshLifetime, RestartVPN: RestartLifetime,
	}
	for _, step := range CascadeSteps {
		lifetimes[step] = SettingsStepLifetime
	}
	for _, step := range SettingsSteps {
		lifetimes[step] = SettingsStepLifetime
	}
	for _, step := range ResumeSteps {
		lifetimes[step] = SettingsStepLifetime
	}
	for _, step := range []string{"addresses", "dns", "dns_wait", "connect", "check_system", "create_user", "install_or_detect", "write_config", "install_agent", "start_service", "verify", "register_node", "wait_agent", "done"} {
		lifetimes["hysteria.install."+step] = HysteriaStepLifetime
	}
	for _, step := range []string{SettingsNetwork, SettingsDNS, SettingsDNSWait, SettingsCleanup} {
		lifetimes[step] = SettingsStepLifetime
	}
	lifetimes["hysteria.uninstall.cleanup"] = HysteriaStepLifetime
	for _, step := range []string{"addresses", "dns", "dns_wait", "prepare", "launch", "poll", "handoff", "register", "agent", "verify", "wait_agent", "apply_settings", "done"} {
		lifetimes["awg.install."+step] = AWGQueueLifetime
	}
	return queue.ExpirationPolicy{Lifetimes: lifetimes, DefaultLifetime: time.Hour}
}
