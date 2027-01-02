package operations

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"laz/internal/common/util"
	"laz/internal/server/agent/common/cascade"
	"laz/internal/server/common/model"
)

func TestConfigurationMarksAmneziaPrivateReplacements(t *testing.T) {
	before := model.AmneziaWGNodeConfig{I1: "old-private", I2: "old-private", I3: "old-private", I4: "old-private", I5: "old-private", HeaderProtectionKey: "unchanged-private"}
	after := before
	after.I1, after.I2, after.I3, after.I4, after.I5 = "new-private", "new-private", "new-private", "new-private", "new-private"
	p := SettingsUpdate{Amnezia: &after, PreviousAmnezia: &before}
	view, err := ConfigurationForMessage("amneziawg.update", "test", p.Message(SettingsApply))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(view.ChangedPrivate, []string{"i1", "i2", "i3", "i4", "i5"}) {
		t.Fatal(view.ChangedPrivate)
	}
	raw, err := json.Marshal(view)
	if err != nil || strings.Contains(string(raw), "-private") {
		t.Fatal("private value escaped projection", err)
	}
}

type historyCascadeLinks struct {
	ConfigurationStore
	links []cascade.Link
}

func (s historyCascadeLinks) CascadeState(context.Context) (cascade.State, error) {
	return cascade.State{Links: s.links}, nil
}

func TestConfigurationRelatedCascadePreviousExit(t *testing.T) {
	oldLink := cascade.Link{ID: util.New(), ExitNodeID: util.New()}
	nextLink := cascade.Link{ID: util.New(), ExitNodeID: util.New()}
	c := CascadeUpdate{CascadeID: util.New(), Previous: &cascade.Membership{LinkID: oldLink.ID}, Plan: cascade.Plan{Link: nextLink}}
	p := SettingsUpdate{Related: []CascadeUpdate{c}}
	for _, missing := range []bool{false, true} {
		view, err := ConfigurationForMessage("hysteria2.update", "test", p.Message(SettingsApply))
		if err != nil {
			t.Fatal(err)
		}
		links := []cascade.Link{nextLink}
		if !missing {
			links = append(links, oldLink)
		}
		if err = view.ResolveReferences(t.Context(), historyCascadeLinks{links: links}); err != nil {
			t.Fatal(err)
		}
		exit := func(side map[string]any) any {
			return side["cascades"].(map[string]any)[c.CascadeID.String()].(map[string]any)["exit_node_id"]
		}
		var want any = oldLink.ExitNodeID
		if missing {
			want = nil
		}
		if exit(view.Before) != want || exit(view.Requested) != nextLink.ExitNodeID {
			t.Fatal("unexpected exits", exit(view.Before), exit(view.Requested))
		}
	}
}

func TestShoesConfigurationEvidence(t *testing.T) {
	before := model.Hysteria2NodeConfig{SettingsJSON: `{"port":443,"salamander":"first-private"}`}
	after := model.Hysteria2NodeConfig{SettingsJSON: `{"port":24443,"salamander":"second-private"}`, EndpointPort: 24443, ObfsEnabled: true}
	p := SettingsUpdate{Shoes: &after, PreviousShoes: &before}
	view, err := ConfigurationForMessage("shoes.update", "test", p.Message(SettingsApply))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(view.ChangedPrivate, []string{"settings.salamander"}) || view.Requested["endpoint_port"] != 24443 {
		t.Fatal(view.ChangedPrivate)
	}
	raw, err := json.Marshal(view)
	if err != nil || strings.Contains(string(raw), "-private") {
		t.Fatal("private value escaped projection", err)
	}
}
