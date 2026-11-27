// Package cascade defines the shared cascade configuration and status contracts.
package cascade

type Action string

const (
	Direct Action = "direct"
	Tunnel Action = "tunnel"
)

type RuleKind string

const (
	Network RuleKind = "network"
	Country RuleKind = "country"
	Domain  RuleKind = "domain"
)

type Rule struct {
	Kind   RuleKind `json:"kind"`
	Values []string `json:"values"`
	Action Action   `json:"action"`
}
type Policy struct {
	Rules   []Rule `json:"rules"`
	Default Action `json:"default"`
}
