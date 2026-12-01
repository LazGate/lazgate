package hy2config

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestACLRulesMigrationAndRepeatedUpdate(t *testing.T) {
	c := Defaults()
	c.ProtectInternal = false
	c.ACLRules = []string{"direct(allowed.example)", "reject(geoip:ir)", "reject(all)"}
	current := map[string]any{"acl": map[string]any{"inline": []any{"reject(old.example)"}}}
	for i := 0; i < 3; i++ {
		var err error
		current, err = c.Runtime(current, "example.com")
		if err != nil {
			t.Fatal(err)
		}
		acl := current["acl"].(map[string]any)
		for _, key := range []string{"inline", "file", "rulesFile"} {
			if _, ok := acl[key]; ok {
				t.Fatalf("retained %s", key)
			}
		}
		got, err := OrdinaryACL(acl)
		if err != nil || !reflect.DeepEqual(got, c.ACLRules) {
			t.Fatalf("rules changed: %v %v", got, err)
		}
		raw, _ := json.Marshal(current)
		if err = json.Unmarshal(raw, &current); err != nil {
			t.Fatal(err)
		}
	}
}

func TestACLImportRejectsAmbiguousOrUneditableRules(t *testing.T) {
	for _, acl := range []map[string]any{
		{"file": "custom.txt"}, {"rulesFile": "custom.yaml"},
		{"inline": []any{"direct(all)"}, "rules": []any{map[string]any{"legacy": "reject(all)"}}},
		{"rules": "invalid"}, {"rules": []any{"direct(all)"}},
		{"rules": []any{map[string]any{"legacy": "direct(all)", "outbound": "reject"}}},
		{"rules": []any{map[string]any{"outbound": "direct"}}},
	} {
		before, _ := json.Marshal(acl)
		if _, err := OrdinaryACL(acl); err == nil {
			t.Fatalf("accepted %s", before)
		}
		after, _ := json.Marshal(acl)
		if string(before) != string(after) {
			t.Fatal("mutated rejected ACL")
		}
	}
}
