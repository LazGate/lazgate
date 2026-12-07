package cascade

import "fmt"

const (
	TransportMark         = 0x40000000
	TransportMask         = TransportMark
	TransportMainPriority = 10119
	TransportStopPriority = 10120
	TransportRuleProtocol = 242
	TransportOwnerFile    = ".transport-rules"
)

var TransportMarkMatch = fmt.Sprintf("%#x/%#x", TransportMark, TransportMask)
