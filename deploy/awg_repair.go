// Package deploy exposes the AWG repair to the panel for interrupted older updates.
package deploy

import _ "embed"

//go:embed migrations/amnezia-agent/20261214T030942Z-pre-remove-empty-awg-instructions.sh
var AWGRepair string
