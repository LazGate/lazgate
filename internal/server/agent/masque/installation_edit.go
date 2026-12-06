package masque

import (
	"context"
	"encoding/json"
	"errors"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/storageerrors"
	"reflect"
	"time"
)

func (i *Installer) publishInstallationInput(s *installState) error {
	st, ok := i.store.(SettingsStore)
	if !ok {
		return errors.New("installation settings storage unavailable")
	}
	current, err := st.GetMasqueNodeConfig(s.NodeID)
	if errors.Is(err, storageerrors.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	c := current
	raw, err := json.Marshal(s.Input.Settings)
	if err != nil {
		return err
	}
	c.EndpointHost, c.SettingsJSON = s.Input.PublicDomain, string(raw)
	c.OutgoingIPv6 = s.OutgoingIPv6
	if !reflect.DeepEqual(c, current) {
		c.ConfigVersionMS = max(time.Now().UnixMilli(), current.ConfigVersionMS+1)
		c.UpdatedAt = time.Now().UTC()
		if _, err = (SettingsOperation{Store: st}).Publish(operations.SettingsUpdate{NodeID: s.NodeID, Masque: &c, PreviousMasque: &current}); err != nil {
			return err
		}
	}
	return provisioning.SaveNetworkPreferences(context.Background(), i.store, s.NodeID, s.Input.OutgoingIPv6, s.DDNSSelection)
}
