// Package configview projects protocol configuration through an explicit allowlist.
// The same schema is consumed by the administration wizard.
package configview

import (
	_ "embed"
	"encoding/json"
	"reflect"
	"sort"
	"strconv"

	"laz/internal/common/domainname"
)

//go:embed fields.json
var definitions []byte
var protocols map[string]any

func init() {
	if err := json.Unmarshal(definitions, &protocols); err != nil {
		panic(err)
	}
}

func Protocol(kind string, value any) any { return project(protocols[kind], value) }

func project(schema, value any) any {
	switch rule := schema.(type) {
	case string:
		if rule == "address" {
			v, _ := value.(string)
			addr, _ := domainname.Address(v)
			return addr
		}
		if rule == "presence" {
			switch v := value.(type) {
			case string:
				return v != ""
			case map[string]any:
				return len(v) > 0
			default:
				return false
			}
		}
		switch value.(type) {
		case string, float64, bool:
			return value
		}
	case []any:
		items, _ := value.([]any)
		out := make([]any, 0, len(items))
		for _, item := range items {
			out = append(out, project(rule[0], item))
		}
		return out
	case map[string]any:
		obj, _ := value.(map[string]any)
		out := map[string]any{}
		for key, child := range rule {
			if v, ok := obj[key]; ok {
				out[key] = project(child, v)
			}
		}
		return out
	}
	return nil
}

//go:embed installation-defaults.json
var installationDefaults []byte

// InstallationDefaults returns an independent snapshot for this installation.
func InstallationDefaults() map[string]any {
	var values map[string]any
	if err := json.Unmarshal(installationDefaults, &values); err != nil {
		panic(err)
	}
	return values
}

//go:embed amnezia-defaults.json
var awgDefaults []byte

func AmneziaDefaults() any {
	var v map[string]any
	if err := json.Unmarshal(awgDefaults, &v); err != nil {
		panic(err)
	}
	return Protocol("amneziawg", v)
}

// ChangedPrivate returns paths only. A replacement can be distinguished from an
// unchanged secret even when both public representations say "set".
func ChangedPrivate(protocol string, before, after any) []string {
	var paths []string
	var visit func(any, any, any, string)
	visit = func(rule, left, right any, path string) {
		switch r := rule.(type) {
		case string:
			if r == "presence" && !reflect.DeepEqual(left, right) {
				paths = append(paths, path)
			}
		case []any:
			a, _ := left.([]any)
			b, _ := right.([]any)
			for i := 0; i < min(len(a), len(b)); i++ {
				visit(r[0], a[i], b[i], path+"."+strconv.Itoa(i))
			}
		case map[string]any:
			a, _ := left.(map[string]any)
			b, _ := right.(map[string]any)
			for key, child := range r {
				childPath := key
				if path != "" {
					childPath = path + "." + key
				}
				visit(child, a[key], b[key], childPath)
			}
		}
	}
	root := "settings"
	if protocol == "amneziawg" {
		root = ""
	}
	visit(protocols[protocol], before, after, root)
	sort.Strings(paths)
	return paths
}
