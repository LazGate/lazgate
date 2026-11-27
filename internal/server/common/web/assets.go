package web

import (
	"io/fs"
	"net/http"
)

// Assets serves the single frontend build at an application-specific URL.
func Assets(prefix string) http.Handler {
	sub, err := fs.Sub(AssetsFS, "vue/dist")
	if err != nil {
		panic(err)
	}
	files := http.StripPrefix(prefix, http.FileServer(http.FS(sub)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, r)
	})
}
