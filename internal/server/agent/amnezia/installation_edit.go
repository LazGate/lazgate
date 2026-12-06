package amnezia

import (
	"context"
	"errors"
	settings "laz/internal/server/agent/amnezia/settings"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/storageerrors"
	"reflect"
)

func (i *Installer) publishInstallationInput(s *AWGState) error {
	st, ok := i.store.(settings.Store)
	if !ok {
		return errors.New("installation settings storage unavailable")
	}
	current, err := st.GetAmneziaWGNodeConfig(s.Identity.NodeID)
	if errors.Is(err, storageerrors.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	c := s.Config
	c.ConfigVersionMS, c.AppliedConfigVersionMS, c.ConfigErrorID, c.UpdatedAt, c.CreatedAt = current.ConfigVersionMS, current.AppliedConfigVersionMS, current.ConfigErrorID, current.UpdatedAt, current.CreatedAt
	if !reflect.DeepEqual(c, current) {
		c, err = settings.Candidate(st, c, current.ConfigVersionMS)
		if err != nil {
			return err
		}
		if err = settings.Publish(st, c, current.ConfigVersionMS, nil); err != nil {
			return err
		}
	}
	s.Config = c
	return provisioning.SaveNetworkPreferences(context.Background(), i.store, s.Identity.NodeID, s.Input.OutgoingIPv6, s.DDNSSelection)
}
