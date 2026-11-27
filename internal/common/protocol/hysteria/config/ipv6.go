package hy2config

func SetOutgoingIPv6(settings *Config, enabled bool) {
	mode := "4"
	if enabled {
		mode = "auto"
	}
	if len(settings.Outbounds) == 0 {
		settings.Outbounds = []Outbound{{Name: "direct", Type: "direct", Mode: mode}}
	}
	for i := range settings.Outbounds {
		if settings.Outbounds[i].Type == "direct" {
			settings.Outbounds[i].Mode = mode
			if !enabled {
				settings.Outbounds[i].BindIPv6 = ""
			}
		}
	}
}
