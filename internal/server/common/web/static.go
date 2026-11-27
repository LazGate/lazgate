package web

import "embed"

// AssetsFS contains web UI assets grouped by application boundary.
//
//go:embed admin/*.html client/*.html all:vue
var AssetsFS embed.FS
