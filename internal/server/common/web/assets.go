package web

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"slices"
	"strings"
)

// Assets only serves the dependency graph of this host's Vite entry points.
// In particular, never serve a directory listing or the build manifest.
func Assets(prefix string, entries ...string) http.Handler {
	sub, err := fs.Sub(AssetsFS, "vue/dist")
	if err != nil {
		panic(err)
	}
	var manifest map[string]struct {
		File                                 string
		Imports, DynamicImports, Assets, CSS []string
	}
	raw, err := fs.ReadFile(sub, "manifest.json")
	if err != nil || json.Unmarshal(raw, &manifest) != nil {
		return http.HandlerFunc(NotFound)
	}
	allowed := map[string]bool{"style.css": true, "THIRD_PARTY_LICENSES.md": true}
	var add func(string)
	add = func(key string) {
		item, ok := manifest[key]
		if !ok || allowed[item.File] {
			return
		}
		allowed[item.File] = true
		for _, files := range [][]string{item.Assets, item.CSS} {
			for _, file := range files {
				allowed[file] = true
			}
		}
		for _, deps := range [][]string{item.Imports, item.DynamicImports} {
			for _, dep := range deps {
				add(dep)
			}
		}
	}
	for key, item := range manifest {
		if slices.Contains(entries, item.File) {
			add(key)
		}
	}
	files := http.StripPrefix(prefix, http.FileServer(http.FS(sub)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, ok := strings.CutPrefix(r.URL.Path, prefix)
		if !ok || !allowed[name] {
			NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, r)
	})
}
