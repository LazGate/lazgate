package hysteria

import (
	"context"
	"encoding/json"
	"errors"
	"laz/internal/common/util"
	settings "laz/internal/server/agent/hysteria/settings"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/storageerrors"
	"net/url"
	"reflect"
	"time"
)

// The stopped operation owns the desired input. Publishing a new desired
// revision does not acknowledge it: ConfirmInstalled still requires an agent ACK.
func (i *Installer) publishInstallationInput(s *InstallState) error {
	current, err := i.store.GetHysteria2NodeConfig(s.NodeID)
	if errors.Is(err, storageerrors.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	st, ok := i.store.(settings.Store)
	if !ok {
		return errors.New("installation settings storage unavailable")
	}
	c := current
	c.EndpointHost, c.EndpointPort = s.PublicDomain, s.Input.HysteriaPort
	c.ObfsEnabled, c.ObfsType, c.ObfsPassword = s.Input.ObfsEnabled, s.Input.ObfsType, s.ObfsPassword
	c.MasqueradeURL, c.MasqueradeFileSetID = s.Input.MasqueradeURL, s.Input.FileSetID
	if s.Input.Settings != nil {
		raw, e := json.Marshal(s.Input.Settings)
		if e != nil {
			return e
		}
		c.SettingsJSON = string(raw)
		c.MasqueradeURL = ""
		if s.Input.Settings.Masquerade.Type == "proxy" {
			u, e := url.Parse(s.Input.Settings.Masquerade.URL)
			if e != nil {
				return e
			}
			u.User = nil
			c.MasqueradeURL = u.String()
		}
	}
	if !reflect.DeepEqual(c, current) {
		c.ConfigVersionMS = max(time.Now().UnixMilli(), current.ConfigVersionMS+1)
		c.UpdatedAt = time.Now().UTC()
		c.ConfigErrorID = util.UUID{}
		if err = settings.Publish(st, c, current.ConfigVersionMS, nil); err != nil {
			return err
		}
	}
	return provisioning.SaveNetworkPreferences(context.Background(), i.store, s.NodeID, s.Input.OutgoingIPv6, s.DDNSSelection)
}
