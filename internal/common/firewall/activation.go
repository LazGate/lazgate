package firewall

import _ "embed"

// ActivationSource is shipped with each executable that can change host UFW state.
//
//go:embed activation.py
var ActivationSource string
