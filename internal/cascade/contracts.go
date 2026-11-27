// Package cascade implements the local cascade agent: routing and GeoIP updates.
package cascade

import contract "laz/internal/common/protocol/cascade"

type Action = contract.Action
type RuleKind = contract.RuleKind
type Rule = contract.Rule
type Policy = contract.Policy
type LinuxSource = contract.LinuxSource
type Participant = contract.Participant
type GeoStatus = contract.GeoStatus

const (
	Direct            = contract.Direct
	Tunnel            = contract.Tunnel
	Network           = contract.Network
	Country           = contract.Country
	Domain            = contract.Domain
	Directory         = contract.Directory
	SchemaVersion     = contract.SchemaVersion
	GeoStateDirectory = contract.GeoStateDirectory
	GeoStateFile      = contract.GeoStateFile
)

func validAction(a Action) bool { return a == Direct || a == Tunnel }
