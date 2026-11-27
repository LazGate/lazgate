package common

import "laz/internal/common/util"

type TelemetryIdentity struct {
	NodeID         util.UUID
	InstallationID util.UUID
	NodeInstanceID util.UUID
}
