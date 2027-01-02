package protocol

const RuntimeDiagnostic = "runtime_diagnostic"
const RuntimeDiagnosticResult = "runtime_diagnostic_result"

func IsRuntimeDiagnostic(command string) bool {
	switch command {
	case ShoesHealth, CollectLogs, DumpStreams, InspectNetwork, InspectAddresses:
		return true
	default:
		return false
	}
}

const (
	ShoesHealth      = "ShoesHealth"
	RestartVPN       = "RestartVPN"
	CollectLogs      = "CollectLogs"
	DumpStreams      = "DumpStreams"
	InspectNetwork   = "InspectNetwork"
	InspectAddresses = "InspectAddresses"
)
