package admin

import (
	"laz/internal/server/common/calendar"
	"math"
	"sort"
	"time"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"laz/internal/server/common/settings"
)

const (
	defaultRange     = 24 * time.Hour
	defaultFreshness = model.NodeHeartbeatFreshness
)

type DashboardStore interface {
	TelemetryTimezone() string
	GetApplicationSettings() (model.ApplicationSettings, error)
	ListNodes() []model.Node
	ListNodeInstanceStates() ([]model.NodeInstance, error)
	ListUsers() []model.User
	ListConnections() []model.Connection
	DashboardTraffic(fromMS, toMS int64, bucket, section string, limit int) ([]model.DashboardUsage, error)
	TrafficUserMetadata([]util.UUID) ([]model.User, []model.Connection, error)
	UsersOnlineConnections([]util.UUID) []model.NodeOnlineConnection
	ListAllNodeOnlineConnections() []model.NodeOnlineConnection
	ListNodeRuntimes() []model.NodeRuntime
	ListNodeStatusIntervals(fromMS, toMS int64) []model.NodeStatusInterval
}

type Dashboard struct {
	store DashboardStore
	now   func() time.Time
}

func NewDashboard(st DashboardStore) *Dashboard {
	return &Dashboard{store: st, now: func() time.Time { return time.Now().UTC() }}
}

type Request struct {
	Section string
	FromMS  int64
	ToMS    int64
	Bucket  string
	Limit   int
}

type Response struct {
	TransitOverTime   []TrafficBucket     `json:"transit_over_time"`
	NodeTrafficSeries []NodeTrafficSeries `json:"node_traffic_series"`
	Range             RangeBucket         `json:"range"`
	Summary           Summary             `json:"summary"`
	TrafficOverTime   []TrafficBucket     `json:"traffic_over_time"`
	Nodes             []NodeRow           `json:"nodes"`
	OnlineUsers       []OnlineUserRow     `json:"online_users"`
	TopUsersByTraffic []UserTrafficRow    `json:"top_users_by_traffic"`
	TrafficByNode     []NodeTrafficRow    `json:"traffic_by_node"`
	Downtime          []DowntimeRow       `json:"downtime"`
}

type NodeTrafficSeries struct {
	NodeID  util.UUID       `json:"node_id"`
	Name    string          `json:"name"`
	Buckets []TrafficBucket `json:"buckets"`
}

type RangeBucket struct {
	FromMS int64  `json:"from_ms"`
	ToMS   int64  `json:"to_ms"`
	Bucket string `json:"bucket"`
}

type Summary struct {
	OnlineNodes       int     `json:"online_nodes"`
	TotalNodes        int     `json:"total_nodes"`
	OnlineUsers       int     `json:"online_users"`
	TotalTrafficBytes int64   `json:"total_traffic_bytes"`
	AvailabilityPct   float64 `json:"availability_percent"`
	OfflineDurationMS int64   `json:"offline_duration_ms"`
}

type TrafficBucket struct {
	BucketStartMS int64  `json:"bucket_start_ms"`
	BucketLabel   string `json:"bucket_label"`
	RXBytes       int64  `json:"rx_bytes"`
	TXBytes       int64  `json:"tx_bytes"`
	TotalBytes    int64  `json:"total_bytes"`
}

type NodeRow struct {
	Type              string    `json:"type"`
	Region            string    `json:"region"`
	NodeID            util.UUID `json:"node_id"`
	Name              string    `json:"name"`
	Status            string    `json:"status"`
	ServiceStatus     string    `json:"service_status"`
	OnlineUsers       int       `json:"online_users"`
	OnlineConnections int       `json:"online_connections"`
	TrafficBytes      int64     `json:"traffic_bytes"`
	AvailabilityPct   float64   `json:"availability_percent"`
	OfflineDurationMS int64     `json:"offline_duration_ms"`
	LastHeartbeatMS   int64     `json:"last_heartbeat_ms"`
}

type OnlineUserRow struct {
	ConnectionID  util.UUID `json:"connection_id"`
	NativeAuthIDs []string  `json:"native_auth_ids"`
	DisplayName   string    `json:"display_name"`
	Nodes         []string  `json:"nodes"`
	Connections   int       `json:"connections"`
	LastSeenMS    int64     `json:"last_seen_ms"`
}

type UserTrafficRow struct {
	UserID       util.UUID `json:"user_id"`
	DisplayName  string    `json:"display_name"`
	TrafficBytes int64     `json:"traffic_bytes"`
	RXBytes      int64     `json:"rx_bytes"`
	TXBytes      int64     `json:"tx_bytes"`
	Online       bool      `json:"online"`
}

type NodeTrafficRow struct {
	NodeID       util.UUID `json:"node_id"`
	Name         string    `json:"name"`
	TrafficBytes int64     `json:"traffic_bytes"`
	Online       bool      `json:"online"`
}

type DowntimeRow struct {
	Window            DowntimeWindow `json:"window"`
	NodeID            util.UUID      `json:"node_id"`
	Name              string         `json:"name"`
	OfflineDurationMS int64          `json:"offline_duration_ms"`
	CurrentlyOffline  bool           `json:"currently_offline"`
}

type trafficAgg struct {
	rx    int64
	tx    int64
	total int64
}

func (s *Dashboard) Build(req Request) (Response, error) {
	wants := func(sections ...string) bool {
		if req.Section == "" {
			return true
		}
		for _, section := range sections {
			if req.Section == section {
				return true
			}
		}
		return false
	}
	loc, err := time.LoadLocation(s.store.TelemetryTimezone())
	if err != nil {
		return Response{}, err
	}
	now := s.now().In(loc)
	fromMS, toMS := normalizeRange(req, now)
	bucket := bucketKind(req.Bucket, toMS-fromMS)
	_, firstBucketEnd := calendar.CalendarBucket(time.UnixMilli(fromMS), bucket, loc)
	policy, err := settings.New(s.store, model.ApplicationSettings{}).Get()
	if err != nil {
		return Response{}, err
	}
	if !firstBucketEnd.After(now.Add(-time.Duration(policy.TrafficRetentionDays) * 24 * time.Hour)) {
		bucket = "month"
	}
	aligned, _ := calendar.CalendarBucket(time.UnixMilli(fromMS), bucket, loc)
	fromMS = aligned.UnixMilli()
	if bucket == "month" {
		_, end := calendar.CalendarBucket(time.UnixMilli(toMS-1), "month", loc)
		toMS = min(end.UnixMilli(), now.UnixMilli())
	}
	limit := req.Limit
	if limit <= 0 {
		limit = 10
	}
	limit = min(limit, 200)
	var nodes []model.Node
	var instances []model.NodeInstance
	if wants("summary", "servers", "downtime", "traffic-servers", "online") {
		nodes = currentNodes(s.store.ListNodes())
		var err error
		instances, err = s.store.ListNodeInstanceStates()
		if err != nil {
			return Response{}, err
		}
	}
	instanceToNode, activeInstance := nodeInstanceMaps(instances)
	runtimes := map[util.UUID]model.NodeRuntime{}
	if wants("summary", "servers", "downtime", "top", "online") {
		runtimes = mapByInstanceRuntime(s.store.ListNodeRuntimes())
	}
	onlineFresh := map[onlineKey][]model.NodeOnlineConnection{}
	if wants("summary", "online") {
		onlineFresh = s.currentOnline(s.store.ListAllNodeOnlineConnections(), runtimes, now)
	}
	var usage []model.DashboardUsage
	if wants("summary", "traffic", "traffic-servers", "servers", "top") {
		var err error
		usage, err = s.store.DashboardTraffic(fromMS, toMS, bucket, req.Section, limit)
		if err != nil {
			return Response{}, err
		}
	}
	var users []model.User
	var connections []model.Connection
	if req.Section == "top" {
		ids := make([]util.UUID, 0, len(usage))
		for _, v := range usage {
			ids = append(ids, v.UserID)
		}
		users, connections, err = s.store.TrafficUserMetadata(ids)
		if err != nil {
			return Response{}, err
		}
		onlineFresh = s.currentOnline(s.store.UsersOnlineConnections(ids), runtimes, now)
	} else if wants("top", "online") {
		users, connections = s.store.ListUsers(), s.store.ListConnections()
	}
	nodeNames := map[util.UUID]string{}
	for _, node := range nodes {
		nodeNames[node.ID] = node.Name
	}

	total := trafficAgg{}
	var regularUsage, transitUsage []model.UsageRecord
	userConnection := map[util.UUID]util.UUID{}
	for _, c := range connections {
		if userConnection[c.UserID].IsZero() {
			userConnection[c.UserID] = c.ID
		}
	}
	byConnection := map[util.UUID]trafficAgg{}
	byNode := map[util.UUID]trafficAgg{}
	for _, rec := range usage {
		if rec.Transit {
			transitUsage = append(transitUsage, rec.UsageRecord)
		} else {
			regularUsage = append(regularUsage, rec.UsageRecord)
			total.rx += rec.RXBytes
			total.tx += rec.TXBytes
			total.total += rec.TotalBytes()
		}
		key := rec.ConnectionID
		if !rec.UserID.IsZero() {
			key = userConnection[rec.UserID]
		}
		connectionTraffic := byConnection[key]
		connectionTraffic.rx += rec.RXBytes
		connectionTraffic.tx += rec.TXBytes
		connectionTraffic.total += rec.TotalBytes()
		byConnection[key] = connectionTraffic
		nodeID := instanceToNode[rec.NodeInstanceID]
		node := byNode[nodeID]
		node.rx += rec.RXBytes
		node.tx += rec.TXBytes
		node.total += rec.TotalBytes()
		byNode[nodeID] = node
	}

	var intervals []model.NodeStatusInterval
	if wants("summary", "servers", "downtime") {
		intervals = s.store.ListNodeStatusIntervals(fromMS, toMS)
	}
	intervalsByInstance := map[util.UUID][]model.NodeStatusInterval{}
	for _, item := range intervals {
		intervalsByInstance[item.NodeInstanceID] = append(intervalsByInstance[item.NodeInstanceID], item)
	}

	nodeRows := make([]NodeRow, 0, len(nodes))
	downtime := []DowntimeRow{}
	onlineNodes := 0
	var totalOffline int64
	var availabilityOnline int64
	var totalNodeDuration int64
	for _, node := range nodes {
		if !wants("summary", "servers", "downtime") {
			continue
		}
		instanceID := activeInstance[node.ID]
		rt := runtimes[instanceID]
		status := currentNodeStatus(rt, now)
		if status == "online" {
			onlineNodes++
		}
		effectiveFromMS := effectiveNodeFromMS(node, fromMS, toMS)
		effectiveDuration := maxInt64(0, toMS-effectiveFromMS)
		offline := offlineDuration(node, intervalsByInstance[instanceID], rt, effectiveFromMS, toMS, now)
		if offline > effectiveDuration {
			offline = effectiveDuration
		}
		onlineDuration := maxInt64(0, effectiveDuration-offline)
		for _, interval := range intervalsByInstance[instanceID] {
			if !interval.VPNObserved {
				continue
			}
			window := NodeDowntimeWindow(effectiveFromMS, toMS, intervalsByInstance[instanceID], rt, rt.AgentInstallationID, now)
			onlineDuration, effectiveDuration = 0, 0
			for _, state := range window.States {
				if state.State == "online" {
					onlineDuration += state.EndMS - state.StartMS
				}
				if state.State == "online" || state.State == "offline" {
					effectiveDuration += state.EndMS - state.StartMS
				}
			}
			break
		}
		availabilityOnline += onlineDuration
		totalNodeDuration += effectiveDuration
		totalOffline += offline
		onlineCount, connectionCount := onlineCountsForInstance(onlineFresh, instanceID, connections)
		row := NodeRow{
			Type: string(node.Type), Region: node.Region,
			NodeID:            node.ID,
			Name:              node.Name,
			Status:            status,
			ServiceStatus:     valueOr(rt.ServiceStatus, "unknown"),
			OnlineUsers:       onlineCount,
			OnlineConnections: connectionCount,
			TrafficBytes:      byNode[node.ID].total,
			AvailabilityPct:   pct(onlineDuration, effectiveDuration),
			OfflineDurationMS: offline,
			LastHeartbeatMS:   util.UnixMilli(rt.LastHeartbeatAt),
		}
		nodeRows = append(nodeRows, row)
		if wants("downtime") {
			window := NodeDowntimeWindow(fromMS, toMS, intervalsByInstance[instanceID], rt, rt.AgentInstallationID, now)
			if len(window.Intervals) > 0 {
				downtime = append(downtime, DowntimeRow{NodeID: node.ID, Name: node.Name, OfflineDurationMS: offline, CurrentlyOffline: status != "online", Window: window})
			}
		}
	}
	sort.Slice(nodeRows, func(i, j int) bool { return nodeRows[i].Name < nodeRows[j].Name })
	sort.Slice(downtime, func(i, j int) bool { return downtime[i].OfflineDurationMS > downtime[j].OfflineDurationMS })

	var onlineUsers []OnlineUserRow
	var topUsers []UserTrafficRow
	if wants("online") {
		onlineUsers = onlineUserRows(onlineFresh, ConnectionNames(users, connections), nodeNames, instanceToNode, limit)
	}
	if wants("top") {
		topUsers = userTrafficRows(byConnection, users, connections, onlineFresh, limit)
	}
	usageByNode := map[util.UUID][]model.UsageRecord{}
	if wants("traffic-servers") {
		for _, record := range usage {
			id := instanceToNode[record.NodeInstanceID]
			usageByNode[id] = append(usageByNode[id], record.UsageRecord)
		}
	}
	nodeSeries := make([]NodeTrafficSeries, 0, len(nodes))
	if wants("traffic-servers") {
		for _, node := range nodes {
			nodeSeries = append(nodeSeries, NodeTrafficSeries{NodeID: node.ID, Name: node.Name, Buckets: trafficBucketsInLocation(usageByNode[node.ID], fromMS, toMS, bucket, loc)})
		}
	}
	var traffic []TrafficBucket
	var transit []TrafficBucket
	if wants("traffic") {
		traffic = trafficBucketsInLocation(regularUsage, fromMS, toMS, bucket, loc)
		transit = trafficBucketsInLocation(transitUsage, fromMS, toMS, bucket, loc)
	}
	return Response{
		TransitOverTime:   transit,
		NodeTrafficSeries: nodeSeries,
		Range:             RangeBucket{FromMS: fromMS, ToMS: toMS, Bucket: bucket},
		Summary:           Summary{OnlineNodes: onlineNodes, TotalNodes: len(nodes), OnlineUsers: len(onlineFresh), TotalTrafficBytes: total.total, AvailabilityPct: pct(availabilityOnline, totalNodeDuration), OfflineDurationMS: totalOffline},
		TrafficOverTime:   traffic,
		Nodes:             nodeRows,
		OnlineUsers:       onlineUsers,
		TopUsersByTraffic: topUsers,
		Downtime:          downtime,
	}, nil
}

type CurrentStatus struct {
	OnlineNodes       int   `json:"online_nodes"`
	TotalNodes        int   `json:"total_nodes"`
	OnlineConnections int   `json:"online_connections"`
	UpdatedAtMS       int64 `json:"updated_at_ms"`
}

// Current status does not load traffic history or depend on a dashboard date range.
func (s *Dashboard) Status() (CurrentStatus, error) {
	now := s.now().UTC()
	nodes := currentNodes(s.store.ListNodes())
	instances, err := s.store.ListNodeInstanceStates()
	if err != nil {
		return CurrentStatus{}, err
	}
	_, active := nodeInstanceMaps(instances)
	runtimes := mapByInstanceRuntime(s.store.ListNodeRuntimes())
	online := s.currentOnline(s.store.ListAllNodeOnlineConnections(), runtimes, now)
	out := CurrentStatus{TotalNodes: len(nodes), OnlineConnections: len(online), UpdatedAtMS: now.UnixMilli()}
	for _, node := range nodes {
		if currentNodeStatus(runtimes[active[node.ID]], now) == "online" {
			out.OnlineNodes++
		}
	}
	return out, nil
}

func currentNodes(nodes []model.Node) []model.Node {
	out := make([]model.Node, 0, len(nodes))
	for _, node := range nodes {
		if node.Status != model.StatusDeleted {
			out = append(out, node)
		}
	}
	return out
}

func normalizeRange(req Request, now time.Time) (int64, int64) {
	to := req.ToMS
	if to <= 0 {
		to = now.UnixMilli()
	}
	from := req.FromMS
	if from <= 0 {
		from = to - int64(defaultRange/time.Millisecond)
	}
	if from >= to {
		from = to - int64(defaultRange/time.Millisecond)
	}
	maxRange := int64((366 * 24 * time.Hour) / time.Millisecond)
	if to-from > maxRange {
		from = to - maxRange
	}
	return from, to
}

func bucketKind(raw string, durationMS int64) string {
	if durationMS > (30 * 24 * time.Hour).Milliseconds() {
		return "month"
	}
	if raw == "hour" || raw == "day" || raw == "month" {
		return raw
	}
	duration := time.Duration(durationMS) * time.Millisecond
	if duration <= 48*time.Hour {
		return "hour"
	}
	if duration <= 45*24*time.Hour {
		return "day"
	}
	return "month"
}

func trafficBucketsInLocation(records []model.UsageRecord, fromMS, toMS int64, kind string, loc *time.Location) []TrafficBucket {
	from, _ := calendar.CalendarBucket(time.UnixMilli(fromMS), kind, loc)
	var buckets []TrafficBucket
	index := map[int64]int{}
	for t := from; t.UnixMilli() < toMS; {
		key := t.UnixMilli()
		index[key] = len(buckets)
		buckets = append(buckets, TrafficBucket{BucketStartMS: key, BucketLabel: bucketLabel(t, kind)})
		_, t = calendar.CalendarBucket(t, kind, loc)
	}
	for _, rec := range records {
		start, _ := calendar.CalendarBucket(time.UnixMilli(maxInt64(fromMS, rec.FromMS)), kind, loc)
		key := start.UnixMilli()
		i, ok := index[key]
		if !ok {
			continue
		}
		buckets[i].RXBytes += rec.RXBytes
		buckets[i].TXBytes += rec.TXBytes
		buckets[i].TotalBytes += rec.TotalBytes()
	}
	return buckets
}

func HourlyTrafficInLocation(records []model.UsageRecord, fromMS, toMS int64, loc *time.Location) []TrafficBucket {
	return trafficBucketsInLocation(records, fromMS, toMS, "hour", loc)
}

func bucketLabel(t time.Time, kind string) string {
	switch kind {
	case "hour":
		return t.Format("15:04")
	case "day":
		return t.Format("Jan 02")
	default:
		return t.Format("2006-01-02")
	}
}

type onlineKey struct {
	connectionID   util.UUID
	nodeInstanceID util.UUID
	nativeAuthID   string
}

func (s *Dashboard) currentOnline(items []model.NodeOnlineConnection, runtimes map[util.UUID]model.NodeRuntime, now time.Time) map[onlineKey][]model.NodeOnlineConnection {
	out := map[onlineKey][]model.NodeOnlineConnection{}
	for _, item := range items {
		rt := runtimes[item.NodeInstanceID]
		if currentNodeStatus(rt, now) != "online" {
			continue
		}
		if item.LastSeenAt.Before(now.Add(-rt.OnlineFreshness())) {
			continue
		}
		key := onlineKey{connectionID: item.ConnectionID}
		if item.ConnectionID.IsZero() {
			key = onlineKey{nodeInstanceID: item.NodeInstanceID, nativeAuthID: item.NativeAuthID}
		}
		out[key] = append(out[key], item)
	}
	return out
}

// ConnectionNames formats labels consistently in dashboard and node telemetry.
func ConnectionNames(userList []model.User, connections []model.Connection) map[util.UUID]string {
	names := map[util.UUID]string{}
	users := map[util.UUID]model.User{}
	for _, user := range userList {
		users[user.ID] = user
	}
	for _, connection := range connections {
		user := users[connection.UserID]
		name := user.DisplayName
		if name == "" {
			name = user.Username
		}
		if connection.Name != "" {
			if name != "" {
				name += " · "
			}
			name += connection.Name
		}
		names[connection.ID] = name
	}
	return names
}

func onlineUserRows(online map[onlineKey][]model.NodeOnlineConnection, names, nodeNames map[util.UUID]string, instanceToNode map[util.UUID]util.UUID, limit int) []OnlineUserRow {
	rows := make([]OnlineUserRow, 0, len(online))
	for _, items := range online {
		nodes := map[string]bool{}
		nativeIDs := map[string]bool{}
		var count int
		var last time.Time
		for _, item := range items {
			nativeIDs[item.NativeAuthID] = true
			nodeID := instanceToNode[item.NodeInstanceID]
			nodes[valueOr(nodeNames[nodeID], nodeID.String())] = true
			count += item.Count
			if item.LastSeenAt.After(last) {
				last = item.LastSeenAt
			}
		}
		nodeList := make([]string, 0, len(nodes))
		for node := range nodes {
			nodeList = append(nodeList, node)
		}
		sort.Strings(nodeList)
		ids := make([]string, 0, len(nativeIDs))
		for id := range nativeIDs {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		id := items[0].ConnectionID
		name := displayName(names, id)
		if id.IsZero() {
			name = "Неизвестное подключение"
		}
		rows = append(rows, OnlineUserRow{ConnectionID: id, NativeAuthIDs: ids, DisplayName: name, Nodes: nodeList, Connections: count, LastSeenMS: util.UnixMilli(last)})
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].LastSeenMS == rows[j].LastSeenMS {
			return rows[i].DisplayName < rows[j].DisplayName
		}
		return rows[i].LastSeenMS > rows[j].LastSeenMS
	})
	return limitRows(rows, limit)
}

func userTrafficRows(traffic map[util.UUID]trafficAgg, users []model.User, connections []model.Connection, online map[onlineKey][]model.NodeOnlineConnection, limit int) []UserTrafficRow {
	byUser := map[util.UUID]trafficAgg{}
	userOnline := map[util.UUID]bool{}
	for _, connection := range connections {
		if len(online[onlineKey{connectionID: connection.ID}]) > 0 {
			userOnline[connection.UserID] = true
		}
		if usage, ok := traffic[connection.ID]; ok {
			agg := byUser[connection.UserID]
			agg.rx += usage.rx
			agg.tx += usage.tx
			agg.total += usage.total
			byUser[connection.UserID] = agg
		}
	}
	rows := make([]UserTrafficRow, 0, len(byUser))
	for _, user := range users {
		if user.System {
			continue
		}
		agg, ok := byUser[user.ID]
		if !ok {
			continue
		}
		name := valueOr(user.DisplayName, valueOr(user.Username, user.ID.String()))
		rows = append(rows, UserTrafficRow{UserID: user.ID, DisplayName: name, TrafficBytes: agg.total, RXBytes: agg.rx, TXBytes: agg.tx, Online: userOnline[user.ID]})
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].TrafficBytes == rows[j].TrafficBytes {
			return rows[i].UserID.String() < rows[j].UserID.String()
		}
		return rows[i].TrafficBytes > rows[j].TrafficBytes
	})
	return limitRows(rows, limit)
}

func effectiveNodeFromMS(node model.Node, fromMS, toMS int64) int64 {
	if node.CreatedAt.IsZero() {
		return fromMS
	}
	createdAtMS := node.CreatedAt.UnixMilli()
	if createdAtMS > toMS {
		return toMS
	}
	if createdAtMS > fromMS {
		return createdAtMS
	}
	return fromMS
}

func offlineDuration(node model.Node, intervals []model.NodeStatusInterval, runtime model.NodeRuntime, fromMS, toMS int64, now time.Time) int64 {
	if runtime.AgentInstallationID.IsZero() || (runtime.LastHeartbeatAt.IsZero() && len(intervals) == 0) {
		if node.CreatedAt.IsZero() {
			return 0
		}
		return intersectDuration(fromMS, toMS, node.CreatedAt.UnixMilli(), toMS)
	}
	var offline int64
	vpnObserved := false
	for _, item := range intervals {
		vpnObserved = vpnObserved || item.VPNObserved
		end := item.EndedAtMS
		if end == 0 {
			end = toMS
		}
		if item.Status != "online" && item.Status != "unknown" {
			offline += intersectDuration(fromMS, toMS, item.StartedAtMS, end)
		}
	}
	if !vpnObserved && currentNodeStatus(runtime, now) != "online" && !runtime.LastHeartbeatAt.IsZero() {
		staleStart := runtime.LastHeartbeatAt.Add(runtime.HeartbeatFreshness()).UnixMilli()
		offline += intersectDuration(fromMS, toMS, staleStart, toMS)
	}
	if offline > toMS-fromMS {
		return toMS - fromMS
	}
	return offline
}

func currentNodeStatus(runtime model.NodeRuntime, now time.Time) string {
	if !runtimeFresh(runtime, now) {
		return "offline"
	}
	if runtime.AgentStatus != "online" {
		return valueOr(runtime.AgentStatus, "offline")
	}
	if runtime.ServiceStatus != "" && runtime.ServiceStatus != "active" {
		return "degraded"
	}
	return "online"
}

func runtimeFresh(runtime model.NodeRuntime, now time.Time) bool {
	return !runtime.AgentInstallationID.IsZero() && !runtime.LastHeartbeatAt.IsZero() && now.Sub(runtime.LastHeartbeatAt) <= runtime.HeartbeatFreshness()
}

// CurrentRuntime hides stale agent and VPN states without changing the last signal time.
func CurrentRuntime(runtime model.NodeRuntime, now time.Time) model.NodeRuntime {
	if !runtimeFresh(runtime, now) {
		runtime.AgentStatus = "offline"
		runtime.ServiceStatus = "unknown"
	}
	return runtime
}

func onlineCountsForInstance(online map[onlineKey][]model.NodeOnlineConnection, instanceID util.UUID, connectionsList []model.Connection) (int, int) {
	var users, connections int
	userByConnection := map[util.UUID]util.UUID{}
	for _, connection := range connectionsList {
		userByConnection[connection.ID] = connection.UserID
	}
	seenUsers := map[util.UUID]bool{}
	for _, items := range online {
		hasNode := false
		for _, item := range items {
			if item.NodeInstanceID != instanceID {
				continue
			}
			hasNode = true
			connections += item.Count
		}
		if hasNode {
			seenUsers[userByConnection[items[0].ConnectionID]] = true
		}
	}
	for userID := range seenUsers {
		if !userID.IsZero() {
			users++
		}
	}
	return users, connections
}

func mapByInstanceRuntime(items []model.NodeRuntime) map[util.UUID]model.NodeRuntime {
	out := map[util.UUID]model.NodeRuntime{}
	for _, item := range items {
		out[item.NodeInstanceID] = item
	}
	return out
}

func nodeInstanceMaps(items []model.NodeInstance) (map[util.UUID]util.UUID, map[util.UUID]util.UUID) {
	instanceToNode, active := map[util.UUID]util.UUID{}, map[util.UUID]util.UUID{}
	for _, item := range items {
		instanceToNode[item.ID] = item.NodeID
		if item.Status == model.StatusActive {
			active[item.NodeID] = item.ID
		}
	}
	return instanceToNode, active
}

func intersectDuration(from, to, a, b int64) int64 {
	start := maxInt64(from, a)
	end := minInt64(to, b)
	if end <= start {
		return 0
	}
	return end - start
}

func pct(num, den int64) float64 {
	if den <= 0 {
		return 100
	}
	value := (float64(num) / float64(den)) * 100
	return math.Round(value*10) / 10
}

func displayName(names map[util.UUID]string, connectionID util.UUID) string {
	if name := names[connectionID]; name != "" {
		return name
	}
	return connectionID.String()
}

func valueOr(value string, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

func limitRows[T any](items []T, limit int) []T {
	if limit <= 0 || len(items) <= limit {
		return items
	}
	return items[:limit]
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func minInt64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}
