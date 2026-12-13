package server

import (
	"context"

	"laz/generated/nodeproto/agentcommon"
	"laz/internal/common/digest"
	"laz/internal/common/util"
	"laz/internal/server/admin"
	adminweb "laz/internal/server/admin/web"
	"laz/internal/server/agent/amnezia"
	"laz/internal/server/agent/cascade"
	"laz/internal/server/agent/hysteria"
	"laz/internal/server/agent/masque"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/preflight"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/updates"
	"laz/internal/server/client"
	clientweb "laz/internal/server/client/web"
	"laz/internal/server/common/audit"
	"laz/internal/server/common/connections"
	"laz/internal/server/common/ddns"
	"laz/internal/server/common/model"
	"laz/internal/server/common/settings"
	"laz/internal/server/common/tokens"
	subscriptionweb "laz/internal/server/subscriptions/web"
)

// Store composes consumer contracts at the application wiring boundary.
// Each service and HTTP application receives only its own contract.
type Store interface {
	ReleaseUnregisteredDDNS(context.Context, util.UUID) error
	updates.Store
	ListAdminIdentityProfiles() []model.AdminIdentityProfile
	ListAdminIdentityProfilesChecked() ([]model.AdminIdentityProfile, error)
	ListAmneziaWGAssignedIPv4(util.UUID) ([]string, error)
	AgentInstallationStore
	admin.AuthStore
	admin.DashboardStore
	admin.UserStore
	amnezia.InstallStore
	amnezia.SettingsStore
	amnezia.Store
	hysteria.InstallStore
	hysteria.SettingsStore
	hysteria.Store
	masque.InstallStore
	masque.SettingsStore
	masque.Store
	operations.AgentSettingsDeliveryStore
	operations.AuthStore
	operations.LifecycleStore
	client.Store
	audit.Store
	connections.Store
	ddns.Store
	settings.Store
	tokens.Store
	adminweb.Store
	cascade.Store
	preflight.Store
	clientweb.Store
	subscriptionweb.Store
	GetAgentSettings() (*agentcommon.AgentSettings, error)
	GetNodeNetworkSettings(context.Context, util.UUID) (*provisioning.NetworkSettings, error)
	SetAmneziaWGConfigResult(util.UUID, int64, util.UUID) error
}

type AgentInstallationStore interface {
	GetActiveAgentInstallationByCertificateFingerprint(digest.SHA256) (model.AgentInstallation, error)
}
