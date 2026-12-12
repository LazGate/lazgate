package operations

func (p CascadeUpdate) PlannedSteps() []string {
	steps := []string{CascadePrepare}
	if p.Detach {
		steps = append(steps, CascadeApply, CascadeFirewall)
		if p.RemoveLink {
			steps = append(steps, CascadeTunnel)
		}
		steps = append(steps, CascadeRoutingVerify)
	} else {
		if p.UpdateTunnel {
			steps = append(steps, CascadeCredentials, CascadeWaitCredentials, CascadeTunnel, CascadeTunnelVerify)
		}
		if p.UpdateRouting {
			steps = append(steps, CascadeFirewall, CascadeApply, CascadeRoutingVerify)
		}
	}
	return append(steps, CascadePublish, CascadeCleanup)
}

func (p SettingsUpdate) PlannedSteps() []string {
	var steps []string
	if p.AddressChange == nil {
		steps = append(steps, SettingsCheck)
	}
	if p.Network != nil {
		steps = append(steps, SettingsNetwork, SettingsDNS, SettingsDNSWait)
	}
	steps = append(steps, SettingsCascadePrepare, SettingsFirewall, SettingsApply)
	for next := p.nextRelated(""); next != SettingsCleanup && next != SettingsPublish; next = p.nextRelated(next) {
		steps = append(steps, next)
	}
	if p.Network != nil {
		steps = append(steps, SettingsCleanup)
	}
	steps = append(steps, SettingsPublish)
	if len(p.Related) > 0 {
		steps = append(steps, SettingsCascadeCleanup)
	}
	return steps
}
