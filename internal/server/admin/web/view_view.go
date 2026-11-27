package web

import (
	"time"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

type User struct {
	System      bool             `json:"system"`
	ID          util.UUID        `json:"id"`
	Username    string           `json:"username"`
	DisplayName string           `json:"display_name"`
	Status      model.UserStatus `json:"status"`
	CreatedAt   time.Time        `json:"created_at"`
	UpdatedAt   time.Time        `json:"updated_at"`
}
type Node struct {
	ID        util.UUID      `json:"id"`
	Name      string         `json:"name"`
	Type      model.NodeType `json:"type"`
	Region    string         `json:"region,omitempty"`
	Status    model.Status   `json:"status"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
}
type Connection struct {
	ID               util.UUID              `json:"id"`
	UserID           util.UUID              `json:"user_id"`
	NodeID           util.UUID              `json:"node_id"`
	Name             string                 `json:"name"`
	Protocol         model.Protocol         `json:"protocol"`
	DesiredStatus    model.ConnectionStatus `json:"desired_status"`
	AppliedStatus    model.ConnectionStatus `json:"applied_status"`
	DesiredVersionMS int64                  `json:"desired_version_ms"`
	AppliedVersionMS int64                  `json:"applied_version_ms"`
	Pending          bool                   `json:"pending"`
	LastErrorID      util.UUID              `json:"last_error_id,omitempty"`
	CreatedAt        time.Time              `json:"created_at"`
	UpdatedAt        time.Time              `json:"updated_at"`
}
type ConnectionSummary struct {
	Connection Connection `json:"connection"`
	Node       Node       `json:"node"`
}
type UserSummary struct {
	User        User                `json:"user"`
	Connections []ConnectionSummary `json:"connections"`
	Configs     []IssuedConfig      `json:"configs"`
	Profiles    []ConfigProfile     `json:"profiles"`
	Generated   time.Time           `json:"generated_at"`
}
type IssuedConfig struct {
	ID           util.UUID        `json:"id"`
	ConnectionID util.UUID        `json:"connection_id"`
	Kind         model.ConfigKind `json:"kind"`
	Slug         string           `json:"slug,omitempty"`
	Name         string           `json:"name"`
	Client       string           `json:"client,omitempty"`
	ContentType  string           `json:"content_type,omitempty"`
	Status       model.Status     `json:"status"`
	CreatedAt    time.Time        `json:"created_at"`
	UpdatedAt    time.Time        `json:"updated_at"`
}
type ConfigProfile struct {
	ID          util.UUID        `json:"id"`
	Protocol    model.Protocol   `json:"protocol"`
	Kind        model.ConfigKind `json:"kind"`
	Slug        string           `json:"slug"`
	Name        string           `json:"name"`
	Client      string           `json:"client,omitempty"`
	ContentType string           `json:"content_type,omitempty"`
	Status      model.Status     `json:"status"`
	CreatedAt   time.Time        `json:"created_at"`
	UpdatedAt   time.Time        `json:"updated_at"`
}
type UserPortalToken struct {
	ID         util.UUID    `json:"id"`
	UserID     util.UUID    `json:"user_id"`
	Status     model.Status `json:"status"`
	ExpiresAt  time.Time    `json:"expires_at,omitempty"`
	LastUsedAt time.Time    `json:"last_used_at,omitempty"`
	CreatedAt  time.Time    `json:"created_at"`
	UpdatedAt  time.Time    `json:"updated_at"`
}

type AuditLog struct {
	ID         util.UUID `json:"id"`
	Actor      string    `json:"actor"`
	Action     string    `json:"action"`
	EntityType string    `json:"entity_type"`
	EntityID   util.UUID `json:"entity_id"`
	Details    string    `json:"details,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

var converter Converter = &ConverterImpl{}

func FilterUsers(items []model.User, status model.UserStatus) []model.User {
	out := []model.User{}
	for _, v := range items {
		if status != "" {
			if v.Status == status {
				out = append(out, v)
			}
			continue
		}
		if v.Status != model.UserStatusDeleted {
			out = append(out, v)
		}
	}
	return out
}
func Users(v []model.User) []User { return converter.ToUsers(v) }
func UserItem(v model.User) User  { return converter.ToUser(v) }

func NodeItem(v model.Node) Node { return converter.ToNode(v) }
func ConnectionItem(v model.Connection) Connection {
	out := converter.ToConnection(v)
	out.Pending = v.Pending()
	return out
}

func ConnectionSummaries(v []model.ConnectionSummary) []ConnectionSummary {
	out := make([]ConnectionSummary, len(v))
	for i := range v {
		out[i] = ConnectionSummary{Connection: ConnectionItem(v[i].Connection), Node: NodeItem(v[i].Node)}
	}
	return out
}
func Summary(v model.UserSummary) UserSummary {
	return UserSummary{User: UserItem(v.User), Connections: ConnectionSummaries(v.Connections), Configs: IssuedConfigs(v.Configs), Profiles: ConfigProfiles(v.Profiles), Generated: v.Generated}
}
func IssuedConfigs(v []model.IssuedConfig) []IssuedConfig { return converter.ToIssuedConfigs(v) }

func ConfigProfiles(v []model.ConfigProfile) []ConfigProfile { return converter.ToConfigProfiles(v) }

func UserPortalTokens(v []model.UserPortalToken) []UserPortalToken {
	return converter.ToUserPortalTokens(v)
}

func AuditLogs(v []model.AuditLog) []AuditLog { return converter.ToAuditLogs(v) }
