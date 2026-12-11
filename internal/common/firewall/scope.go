package firewall

import "fmt"

func UFWListenerScope(flow Flow) (string, error) {
	if _, err := AllowArguments(flow); err != nil {
		return "", err
	}
	if flow.Direction != Incoming || flow.Source.IsValid() || flow.Input != "" || flow.Port == 0 {
		return "", fmt.Errorf("invalid listener scope: %s", flow)
	}
	if !flow.Destination.IsValid() {
		return string(flow.Transport), nil
	}
	if !flow.Destination.IsSingleIP() || flow.Destination.Addr().IsLoopback() {
		return "", fmt.Errorf("invalid bound listener scope: %s", flow)
	}
	return "bind/" + string(flow.Transport) + "/" + flow.Destination.String(), nil
}
func UFWRouteScope(flow Flow) (string, error) {
	if _, err := AllowArguments(flow); err != nil {
		return "", err
	}
	if flow.Direction != Routed || flow.Transport != "" || flow.Port != 0 || flow.Destination.IsValid() {
		return "", fmt.Errorf("invalid VPN route scope: %s", flow)
	}
	return "route/" + flow.Input + "/" + flow.Output + "/" + flow.Source.Masked().String(), nil
}
