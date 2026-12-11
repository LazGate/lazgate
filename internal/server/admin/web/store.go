package web

import (
	"context"
	"time"

	"laz/internal/common/digest"
	"laz/internal/common/util"
	"laz/internal/server/admin"
	amneziasettings "laz/internal/server/agent/amnezia/settings"
	hysteriasettings "laz/internal/server/agent/hysteria/settings"
	"laz/internal/server/agent/preflight"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/access"
	"laz/internal/server/common/ddns"
	"laz/internal/server/common/model"
	"laz/internal/server/common/sessionstreams"
	"laz/internal/server/common/web"
)

// Store composes the contracts used by the administrator HTTP handlers.
type Store interface {
	RevokeAuthSessionsByIdentityID(util.UUID) error
	GetActiveNodeInstanceView(util.UUID) (model.NodeInstance, error)
	GetActiveAgentInstallation(util.UUID) (model.AgentInstallation, error)
	UserListPage(model.UserStatus, string, int, int) ([]model.UserListEntry, int, error)
	UserTrafficTotalsFor(int64, int64, []util.UUID) (map[util.UUID]model.UserTrafficTotals, error)
	Summary(util.UUID) (model.UserSummary, error)
	ConnectionGroups(util.UUID) ([]model.ConnectionGroup, error)
	UserNodeInstanceStates(util.UUID) ([]model.NodeInstance, error)
	UserNodeRuntimes(util.UUID) ([]model.NodeRuntime, error)
	UserOnlineConnections(util.UUID) []model.NodeOnlineConnection
	NodeConnectionNames(util.UUID) (map[util.UUID]string, error)
	NodePublicAddresses(context.Context, util.UUID) (map[util.UUID]model.NodePublicAddress, error)
	GetHysteriaFileSetManifest(digest.SHA256) (string, error)
	UpdateAuthSessionPresence(util.UUID, time.Time, time.Time) (model.AuthSession, error)
	admin.BootstrapInviteStore
	admin.QueueNodes
	admin.SettingsStore
	admin.UserAccessStore
	amneziasettings.Store
	hysteriasettings.Store
	provisioning.SSHTrustStore
	access.Store
	ddns.Store
	web.PreferencesStore
	admin.AdministratorStore
	admin.PasswordChangeStore
	admin.AuditStore
	admin.InviteStore
	admin.NodeStore
	admin.PolicyStore
	preflight.Store
	ConfirmSSHHostKey(context.Context, string, int, provisioning.SSHHostKey, provisioning.SSHHostKey) error
	CreateAuditLog(model.AuditLog) (model.AuditLog, error)
	DeleteAccessPolicy(util.UUID) error
	GetAuditLog(util.UUID) (model.AuditLog, error)
	GetConnection(id util.UUID) (model.Connection, error)
	GetHysteriaFileSet(digest.SHA256) (model.HysteriaFileSet, error)
	ListAdminInvites() []model.AdminInvite
	ListInstanceStatusIntervals(instanceID util.UUID, fromMS int64, toMS int64) ([]model.NodeStatusInterval, error)
	ListPolicyAssignments() ([]model.UserPolicyTag, error)
	ListUsers() []model.User
	NodeUsageSummary(instanceID util.UUID, fromMS int64, toMS int64, section string) (model.NodeUsageSummary, error)
	PruneHysteriaFileSets(time.Time) error
	PutHysteriaFileSet(model.HysteriaFileSet) error
	SessionStreams() *sessionstreams.Registry
	SetUserPolicies(util.UUID, []util.UUID) error
	TelemetryTimezone() string
	UserTelemetry(userID util.UUID, fromMS int64, toMS int64, hourly bool) (model.UserTelemetry, error)
}
