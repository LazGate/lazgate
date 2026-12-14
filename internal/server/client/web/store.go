package web

import (
	"context"
	"time"

	"laz/internal/common/digest"
	accesstoken "laz/internal/common/security/token"
	"laz/internal/common/util"
	"laz/internal/server/client"
	"laz/internal/server/common/connections"
	"laz/internal/server/common/model"
	"laz/internal/server/common/tokens"
	"laz/internal/server/common/web"
	"laz/internal/server/subscriptions"
)

// Store declares the persistence operations required by this consumer.
type Store interface {
	subscriptions.ExportStore
	connections.ActivityStore
	ClientTraffic(context.Context, util.UUID, int64, int64, int64) ([]model.ClientTrafficPoint, error)
	GetApplicationSettings() (model.ApplicationSettings, error)
	ReusableConnectionSubscriptionToken(util.UUID, time.Time) (model.ConnectionSubscriptionToken, error)
	SubscriptionCode(accesstoken.Token) (string, error)
	ConnectionGroupToken(util.UUID) (accesstoken.Token, error)
	ConnectionGroups(util.UUID) ([]model.ConnectionGroup, error)
	ListClientProfiles(string) ([]model.ClientProfile, error)
	SummaryMetadata(util.UUID) (model.UserSummary, error)
	UpdateAuthSessionPresence(util.UUID, time.Time, time.Time) (model.AuthSession, error)
	tokens.PortalStore
	web.PreferencesStore
	client.AuthStore

	GetActiveAuthSessionByTokenHash(tokenHash digest.SHA256) (model.AuthSession, error)
	GetAuthSessionByRefreshHashForRotation(refreshHash digest.SHA256, graceWindow time.Duration) (model.AuthSession, error)
	ListNodes() []model.Node
	RotateAuthRefreshToken(oldRefreshHash digest.SHA256, tokenHash digest.SHA256, expiresAt time.Time, refreshHash digest.SHA256, refreshExpiresAt time.Time, graceWindow time.Duration) (model.RefreshTokenRotation, error)
	TelemetryTimezone() string
}
