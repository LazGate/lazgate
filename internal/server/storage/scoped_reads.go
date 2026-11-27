package store

import (
	"strings"
	"time"

	"laz/internal/common/persistence"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

func sqlPlaceholders(n int) string { return strings.TrimSuffix(strings.Repeat("?,", n), ",") }

func (s *SQLStore) TrafficUserMetadata(ids []util.UUID) ([]model.User, []model.Connection, error) {
	if len(ids) == 0 {
		return nil, nil, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := s.query(`select id,username,display_name,"system_user" from users where id in (`+sqlPlaceholders(len(ids))+`)`, args...)
	if err != nil {
		return nil, nil, err
	}
	var users []model.User
	for rows.Next() {
		var u model.User
		if err := rows.Scan(&u.ID, &u.Username, &u.DisplayName, &u.System); err != nil {
			rows.Close()
			return nil, nil, err
		}
		users = append(users, u)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, nil, err
	}
	rows, err = s.query(`select id,user_id from connections where user_id in (`+sqlPlaceholders(len(ids))+`)`, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var connections []model.Connection
	for rows.Next() {
		var c model.Connection
		if err := rows.Scan(&c.ID, &c.UserID); err != nil {
			return nil, nil, err
		}
		connections = append(connections, c)
	}
	return users, connections, rows.Err()
}
func (s *SecureStore) TrafficUserMetadata(ids []util.UUID) ([]model.User, []model.Connection, error) {
	return s.inner.TrafficUserMetadata(ids)
}

func (s *SQLStore) UsersOnlineConnections(ids []util.UUID) []model.NodeOnlineConnection {
	if len(ids) == 0 {
		return nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	return s.listNodeOnlineConnections(` and connection_id in (select id from connections where user_id in (`+sqlPlaceholders(len(ids))+`)) order by node_instance_id,connection_id`, args...)
}
func (s *SecureStore) UsersOnlineConnections(ids []util.UUID) []model.NodeOnlineConnection {
	return s.inner.UsersOnlineConnections(ids)
}

func (s *SQLStore) ReusableUserPortalToken(id util.UUID, at time.Time) (model.UserPortalToken, error) {
	return s.scanUserPortalToken(s.queryRow(userPortalTokenSelect+` where user_id=? and status='active' and token_encrypted<>'' and `+s.tokenUnexpiredPredicate()+` order by created_at,id limit 1`, id, ts(at)))
}

func (s *SQLStore) ReusableConnectionSubscriptionToken(id util.UUID, at time.Time) (model.ConnectionSubscriptionToken, error) {
	return s.scanConnectionSubscriptionToken(s.queryRow(connectionSubscriptionTokenSelect+` where connection_id=? and status='active' and token_encrypted<>'' and `+s.tokenUnexpiredPredicate()+` order by created_at,id limit 1`, id, ts(at)))
}

func (s *SQLStore) tokenUnexpiredPredicate() string {
	if s.dialect == persistence.DialectPostgres {
		return `(expires_at is null or cast(expires_at as timestamptz)>=cast(? as timestamptz))`
	}
	return `(expires_at is null or julianday(expires_at)>=julianday(?))`
}

func (s *SQLStore) GetConnectionSubscriptionToken(id util.UUID) (model.ConnectionSubscriptionToken, error) {
	return s.scanConnectionSubscriptionToken(s.queryRow(connectionSubscriptionTokenSelect+` where id=?`, id))
}

func (s *SecureStore) ReusableUserPortalToken(id util.UUID, at time.Time) (model.UserPortalToken, error) {
	return s.inner.ReusableUserPortalToken(id, at)
}
func (s *SecureStore) ReusableConnectionSubscriptionToken(id util.UUID, at time.Time) (model.ConnectionSubscriptionToken, error) {
	return s.inner.ReusableConnectionSubscriptionToken(id, at)
}
func (s *SecureStore) GetConnectionSubscriptionToken(id util.UUID) (model.ConnectionSubscriptionToken, error) {
	return s.inner.GetConnectionSubscriptionToken(id)
}

func (s *SQLStore) ListAmneziaWGAssignedIPv4(node util.UUID) ([]string, error) {
	rows, err := s.query(`select assigned_ipv4 from amneziawg_connection_materials where node_id=?`, node)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var ip string
		if err := rows.Scan(&ip); err != nil {
			return nil, err
		}
		out = append(out, ip)
	}
	return out, rows.Err()
}
func (s *SecureStore) ListAmneziaWGAssignedIPv4(node util.UUID) ([]string, error) {
	return s.inner.ListAmneziaWGAssignedIPv4(node)
}

func (s *SQLStore) UserConnections(id util.UUID) ([]model.ConnectionSummary, error) {
	rows, err := s.query(`select c.id,c.user_id,c.node_id,c.name,c.protocol,c.desired_status,c.applied_status,c.desired_version_ms,c.applied_version_ms,c.last_error_id,c.created_at,c.updated_at,n.id,n.name,n.type,n.region,n.status,n.created_at,n.updated_at from connections c join nodes n on n.id=c.node_id where c.user_id=? order by c.created_at,c.id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.ConnectionSummary
	for rows.Next() {
		var v model.ConnectionSummary
		c, n := &v.Connection, &v.Node
		var cc, cu, nc, nu string
		if err := rows.Scan(&c.ID, &c.UserID, &c.NodeID, &c.Name, &c.Protocol, &c.DesiredStatus, &c.AppliedStatus, &c.DesiredVersionMS, &c.AppliedVersionMS, &c.LastErrorID, &cc, &cu, &n.ID, &n.Name, &n.Type, &n.Region, &n.Status, &nc, &nu); err != nil {
			return nil, err
		}
		c.CreatedAt, c.UpdatedAt, n.CreatedAt, n.UpdatedAt = parseTS(cc), parseTS(cu), parseTS(nc), parseTS(nu)
		out = append(out, v)
	}
	return out, rows.Err()
}
func (s *SecureStore) UserConnections(id util.UUID) ([]model.ConnectionSummary, error) {
	return s.inner.UserConnections(id)
}

// Status readers never load management credentials.
func (s *SQLStore) nodeInstanceStates(user util.UUID) ([]model.NodeInstance, error) {
	query := `select id,node_id,status,created_at from node_instances`
	var args []any
	if !user.IsZero() {
		query += ` where node_id in (select node_id from connections where user_id=?)`
		args = append(args, user)
	}
	query += ` order by created_at,id`
	rows, err := s.query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.NodeInstance
	for rows.Next() {
		var v model.NodeInstance
		var created string
		if err := rows.Scan(&v.ID, &v.NodeID, &v.Status, &created); err != nil {
			return nil, err
		}
		v.CreatedAt = parseTS(created)
		out = append(out, v)
	}
	return out, rows.Err()
}
func (s *SQLStore) ListNodeInstanceStates() ([]model.NodeInstance, error) {
	return s.nodeInstanceStates(util.UUID{})
}
func (s *SecureStore) ListNodeInstanceStates() ([]model.NodeInstance, error) {
	return s.inner.ListNodeInstanceStates()
}
func (s *SQLStore) UserNodeInstanceStates(id util.UUID) ([]model.NodeInstance, error) {
	return s.nodeInstanceStates(id)
}
func (s *SecureStore) UserNodeInstanceStates(id util.UUID) ([]model.NodeInstance, error) {
	return s.inner.UserNodeInstanceStates(id)
}

func (s *SQLStore) UserNodeRuntimes(id util.UUID) ([]model.NodeRuntime, error) {
	rows, err := s.query(nodeRuntimeSelect+` where node_instance_id in (select i.id from node_instances i join connections c on c.node_id=i.node_id where c.user_id=?) order by updated_at desc`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.NodeRuntime
	for rows.Next() {
		v, err := scanNodeRuntime(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func (s *SecureStore) UserNodeRuntimes(id util.UUID) ([]model.NodeRuntime, error) {
	return s.inner.UserNodeRuntimes(id)
}
func (s *SQLStore) UserOnlineConnections(id util.UUID) []model.NodeOnlineConnection {
	return s.listNodeOnlineConnections(` and connection_id in (select id from connections where user_id=?) order by node_instance_id,connection_id`, id)
}
func (s *SecureStore) UserOnlineConnections(id util.UUID) []model.NodeOnlineConnection {
	return s.inner.UserOnlineConnections(id)
}

func (s *SQLStore) NodeConnectionNames(node util.UUID) (map[util.UUID]string, error) {
	rows, err := s.query(`select c.id,c.name,coalesce(nullif(u.display_name,''),nullif(u.username,''),'') from connections c join users u on u.id=c.user_id where c.node_id=?`, node)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[util.UUID]string{}
	for rows.Next() {
		var id util.UUID
		var name, label string
		if err := rows.Scan(&id, &name, &label); err != nil {
			return nil, err
		}
		if name != "" {
			if label != "" {
				label += " · "
			}
			label += name
		}
		out[id] = label
	}
	return out, rows.Err()
}
func (s *SecureStore) NodeConnectionNames(node util.UUID) (map[util.UUID]string, error) {
	return s.inner.NodeConnectionNames(node)
}

func (s *SQLStore) ListActiveNodeInstanceViews() ([]model.NodeInstance, error) {
	rows, err := s.query(`select id,node_id,host,ssh_port,ssh_user,status from node_instances where status='active' order by activated_at desc,created_at desc,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.NodeInstance
	for rows.Next() {
		var v model.NodeInstance
		if err := rows.Scan(&v.ID, &v.NodeID, &v.Host, &v.SSHPort, &v.SSHUser, &v.Status); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func (s *SecureStore) ListActiveNodeInstanceViews() ([]model.NodeInstance, error) {
	return s.inner.ListActiveNodeInstanceViews()
}

func (s *SQLStore) GetActiveNodeInstanceView(id util.UUID) (model.NodeInstance, error) {
	var v model.NodeInstance
	err := s.queryRow(`select id,node_id,host,ssh_port,ssh_user,status from node_instances where node_id=? and status='active' order by activated_at desc,created_at desc limit 1`, id).Scan(&v.ID, &v.NodeID, &v.Host, &v.SSHPort, &v.SSHUser, &v.Status)
	return v, convertErr(err)
}
func (s *SecureStore) GetActiveNodeInstanceView(id util.UUID) (model.NodeInstance, error) {
	return s.inner.GetActiveNodeInstanceView(id)
}
func (s *SQLStore) GetActiveAgentInstallation(id util.UUID) (model.AgentInstallation, error) {
	return scanAgentInstallation(s.queryRow(agentInstallationSelect+` where node_instance_id=? and status='active' order by created_at,id limit 1`, id))
}
func (s *SecureStore) GetActiveAgentInstallation(id util.UUID) (model.AgentInstallation, error) {
	return s.inner.GetActiveAgentInstallation(id)
}
func (s *SQLStore) NodeOnlineCounts() (map[util.UUID]int, error) {
	rows, err := s.query(`select node_instance_id,sum(count) from node_online_connections o where not exists(select 1 from connections c join users u on u.id=c.user_id where c.id=o.connection_id and u."system_user"=1) group by node_instance_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[util.UUID]int{}
	for rows.Next() {
		var id util.UUID
		var count int
		if err := rows.Scan(&id, &count); err != nil {
			return nil, err
		}
		out[id] = count
	}
	return out, rows.Err()
}
func (s *SecureStore) NodeOnlineCounts() (map[util.UUID]int, error) {
	return s.inner.NodeOnlineCounts()
}
