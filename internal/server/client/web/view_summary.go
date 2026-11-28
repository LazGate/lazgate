package web

import (
	"time"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

type User struct {
	ID          util.UUID        `json:"id"`
	Username    string           `json:"username"`
	DisplayName string           `json:"display_name"`
	Status      model.UserStatus `json:"status"`
	CreatedAt   time.Time        `json:"created_at"`
	UpdatedAt   time.Time        `json:"updated_at"`
}
type Connection struct {
	ID            util.UUID              `json:"id"`
	UserID        util.UUID              `json:"user_id"`
	NodeID        util.UUID              `json:"node_id"`
	Name          string                 `json:"name"`
	Protocol      model.Protocol         `json:"protocol"`
	DesiredStatus model.ConnectionStatus `json:"desired_status"`
	AppliedStatus model.ConnectionStatus `json:"applied_status"`
	Pending       bool                   `json:"pending"`
	CreatedAt     time.Time              `json:"created_at"`
	UpdatedAt     time.Time              `json:"updated_at"`
}
type Node struct {
	ID     util.UUID      `json:"id"`
	Name   string         `json:"name"`
	Type   model.NodeType `json:"type"`
	Region string         `json:"region,omitempty"`
	Status model.Status   `json:"status"`
}
type ConnectionSummary struct {
	Connection Connection `json:"connection"`
	Node       Node       `json:"node"`
}

type ConfigProfile struct {
	GroupID     util.UUID    `json:"group_id"`
	Client      string       `json:"client"`
	ID          util.UUID    `json:"id"`
	Slug        string       `json:"slug"`
	Name        string       `json:"name"`
	Description string       `json:"description"`
	Status      model.Status `json:"status"`
	CreatedAt   time.Time    `json:"created_at"`
	UpdatedAt   time.Time    `json:"updated_at"`
}
type Session struct {
	ID        util.UUID    `json:"id"`
	UserID    util.UUID    `json:"user_id"`
	Status    model.Status `json:"status"`
	ExpiresAt time.Time    `json:"expires_at,omitempty"`
	CreatedAt time.Time    `json:"created_at"`
	UpdatedAt time.Time    `json:"updated_at"`
}
type EffectiveConnectionPolicy struct {
	AllowedNodeIDs  []util.UUID `json:"allowed_node_ids"`
	ConnectionLimit int         `json:"connection_limit"`
}

var converter Converter = &ConverterImpl{}

func EffectivePolicyItem(v model.EffectiveConnectionPolicy) EffectiveConnectionPolicy {
	return EffectiveConnectionPolicy{AllowedNodeIDs: v.AllowedNodeIDs, ConnectionLimit: v.ConnectionLimit}
}
func UserItem(v model.User) User { return converter.ToUser(v) }
func NodeItem(v model.Node) Node { return converter.ToNode(v) }
func ConnectionItem(v model.Connection) Connection {
	out := converter.ToConnection(v)
	out.Pending = v.Pending()
	return out
}
func ConfigProfileItem(v model.ClientProfile) ConfigProfile { return converter.ToConfigProfile(v) }

func SessionItem(v model.SessionView) Session { return converter.ToSession(v) }
func Summary(summary model.UserSummary) map[string]any {
	return map[string]any{"user": UserItem(summary.User), "connections": ActiveConnections(summary), "profiles": ActiveProfiles(summary), "generated_at": summary.Generated}
}
func ActiveProfiles(summary model.UserSummary) []ConfigProfile {
	out := []ConfigProfile{}
	for _, v := range summary.Profiles {
		if v.Status == model.StatusActive {
			out = append(out, ConfigProfileItem(v))
		}
	}
	return out
}

func ActiveConnections(summary model.UserSummary) []ConnectionSummary {
	items := activeConnections(summary)
	out := make([]ConnectionSummary, len(items))
	for i, v := range items {
		out[i] = ConnectionSummary{Connection: ConnectionItem(v.Connection), Node: converter.ToNode(v.Node)}
	}
	return out
}
func activeConnections(summary model.UserSummary) []model.ConnectionSummary {
	out := []model.ConnectionSummary{}
	for _, v := range summary.Connections {
		if v.Connection.DesiredStatus != model.ConnectionStatusDeleted {
			out = append(out, v)
		}
	}
	return out
}
