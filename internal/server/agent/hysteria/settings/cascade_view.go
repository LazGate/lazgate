package hysteriasettings

import (
	"context"
	"fmt"
	"gopkg.in/yaml.v3"
	"laz/internal/common/util"
	"laz/internal/server/agent/common/cascade"
	"laz/internal/server/agent/provisioning"
)

type ManagedCascadeView struct {
	ExitID   util.UUID `json:"exit_id"`
	ExitName string    `json:"exit_name"`
	Outbound string    `json:"outbound"`
	Rules    []string  `json:"rules"`
}

func ManagedCascade(ctx context.Context, st Store, id util.UUID) (*ManagedCascadeView, error) {
	db, ok := st.(cascade.Store)
	if !ok {
		return nil, nil
	}
	state, err := db.CascadeState(ctx)
	if err != nil {
		return nil, err
	}
	for _, m := range state.Memberships {
		if m.NodeID != id {
			continue
		}
		countries := map[string]bool{}
		for _, c := range provisioning.SupportedCountries() {
			countries[c] = true
		}
		raw, e := CascadeConfiguration([]byte("outbounds: []\n"), m.Policy, countries)
		if e != nil {
			return nil, e
		}
		var config map[string]any
		if e = yaml.Unmarshal(raw, &config); e != nil {
			return nil, e
		}
		view := &ManagedCascadeView{Outbound: "name: " + CascadeOutbound + "\ntype: hysteria2", Rules: []string{}}
		for _, r := range config["acl"].(map[string]any)["rules"].([]any) {
			rule := r.(map[string]any)
			match, _ := rule["match"].(string)
			if match == "" {
				match = "all"
			}
			view.Rules = append(view.Rules, fmt.Sprintf("%s: %s", rule["outbound"], match))
		}
		for _, l := range state.Links {
			if l.ID == m.LinkID {
				view.ExitID = l.ExitNodeID
				n, e := st.GetNode(l.ExitNodeID)
				if e != nil {
					return nil, e
				}
				view.ExitName = n.Name
			}
		}
		return view, nil
	}
	return nil, nil
}
