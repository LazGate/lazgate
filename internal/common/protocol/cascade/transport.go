package cascade

import "fmt"

const (
	TransportMark         = 0x40000000
	TransportMask         = TransportMark
	TransportMainPriority = 10119
	TransportStopPriority = 10120
	TransportRuleProtocol = 242
	TransportOwnerFile    = ".transport-rules"
	// The separate awg-quick comment preserves the requested MTU when MTU is
	// rewritten to the effective value for the current transport path.
	ExitMTUComment = "# LazGate exit MTU = "
)

var TransportMarkMatch = fmt.Sprintf("%#x/%#x", TransportMark, TransportMask)

const (
	RestartDropInName        = "65-lazgate-cascade-restart.conf"
	RoutingRestartDependency = "[Unit]\nPartOf=awg-quick@lz-awg-out.service\n"
	SourceRestartDependency  = "[Unit]\nPartOf=lazgate-cascade-routing.service\n"
)
