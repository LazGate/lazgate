package protocol

// LifecycleHeader is sent after authenticating the agent, before any commands.
const LifecycleHeader = "lazgate-node-status"
const ServerInMaintenance = "SERVER_IN_MAINTENANCE"

const (
	NodeActive      = "active"
	NodeMaintenance = "maintenance"
	NodeResuming    = "resuming"
)

func ValidNodeLifecycle(v string) bool {
	return v == NodeActive || v == NodeMaintenance || v == NodeResuming
}
