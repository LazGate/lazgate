// Package enrollment wires protocol-specific preparation into the shared connection workflow.
package enrollment

import (
	awg "laz/internal/server/agent/amnezia/enrollment"
	hy2 "laz/internal/server/agent/hysteria/enrollment"
	masque "laz/internal/server/agent/masque/enrollment"
	"laz/internal/server/common/connections"
	"laz/internal/server/common/model"
)

type Store interface {
	awg.Store
	hy2.Store
	masque.Store
}

func Adapters(st Store, newPassword func() (string, error)) map[model.NodeType]connections.Preparer {
	return map[model.NodeType]connections.Preparer{
		model.NodeTypeNativeShoes:     (hy2.Adapter{Store: st, NewPassword: newPassword}).Prepare,
		model.NodeTypeNativeHy2:       (hy2.Adapter{Store: st, NewPassword: newPassword}).Prepare,
		model.NodeTypeNativeMasque:    (masque.Adapter{Store: st, NewPassword: newPassword}).Prepare,
		model.NodeTypeNativeAmneziaWG: (awg.Adapter{Store: st}).Prepare,
	}
}
