package store

import (
	"database/sql"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

func TestOnlineBatch(t *testing.T) {
	t.Run("SQLite", func(t *testing.T) { testOnlineBatch(t, openTargetSQLite(t)) })
	t.Run("Postgres", func(t *testing.T) {
		base := strings.TrimSpace(os.Getenv("LAZ_TEST_POSTGRES_URL"))
		if base == "" {
			t.Skip("set LAZ_TEST_POSTGRES_URL to run PostgreSQL integration tests")
		}
		db, err := sql.Open("pgx", base)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		schema := NewID("online").String()
		if _, err := db.Exec("create schema " + quotePostgresIdentifier(schema)); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _, _ = db.Exec("drop schema " + quotePostgresIdentifier(schema) + " cascade") })
		s, err := OpenPostgres(postgresURLWithSchema(t, base, schema))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() })
		testOnlineBatch(t, s)
	})
}

func TestOnlineSnapshotDoesNotUpdateParentKey(t *testing.T) {
	s := openTargetSQLite(t)
	node := mustCreateNode(t, s, model.NodeTypeNativeHy2, "online-parent-key")
	instance, err := s.CreateNodeInstance(model.NodeInstance{NodeID: node.ID, Host: "192.0.2.92"})
	if err != nil {
		t.Fatal(err)
	}
	// Even SET id=id makes SQLite check the referencing historical tables.
	if _, err := s.db.Exec(`create trigger reject_online_parent_update before update of id on node_instances begin select raise(abort, 'do not update parent key'); end`); err != nil {
		t.Fatal(err)
	}
	for _, snapshot := range [][]model.NodeOnlineConnection{
		{{NativeAuthID: "unknown", Count: 1, LastSeenAt: time.Now()}}, nil,
	} {
		if err := s.UpsertNodeOnlineConnections(instance.ID, snapshot); err != nil {
			t.Fatal(err)
		}
	}
}

func testOnlineBatch(t *testing.T, s *SQLStore) {
	t.Helper()
	node := mustCreateNode(t, s, model.NodeTypeNativeHy2, "online-batch")
	instance, err := s.CreateNodeInstance(model.NodeInstance{NodeID: node.ID, Host: "192.0.2.91"})
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Truncate(time.Millisecond)
	users := make([]util.UUID, 451)
	for i := range users {
		users[i] = mustCreateUser(t, s, fmt.Sprintf("online-user-%d", i)).ID
	}
	// Cross ownership, activity and snapshot-insert chunk boundaries.
	snapshot := make([]model.NodeOnlineConnection, 901)
	for i := range snapshot {
		bundle, err := s.CreateConnectionBundle(testHysteriaBundle(users[i%len(users)], node.ID, fmt.Sprintf("device-%d", i)))
		if err != nil {
			t.Fatal(err)
		}
		snapshot[i] = model.NodeOnlineConnection{
			ConnectionID: bundle.Connection.ID, NativeAuthID: fmt.Sprintf("native-%d", i),
			Count: 1, LastSeenAt: at.Add(time.Duration(i) * time.Millisecond),
		}
	}
	write := func(items []model.NodeOnlineConnection) {
		t.Helper()
		if err := s.UpsertNodeOnlineConnections(instance.ID, items); err != nil {
			t.Fatal(err)
		}
	}
	activity := func() map[util.UUID]int64 {
		t.Helper()
		rows, err := s.query("select user_id, last_seen_ms from user_activity")
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		got := make(map[util.UUID]int64)
		for rows.Next() {
			var user util.UUID
			var last int64
			if err := rows.Scan(&user, &last); err != nil {
				t.Fatal(err)
			}
			got[user] = last
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return got
	}
	wantActivity := make(map[util.UUID]int64)
	for i, item := range snapshot {
		wantActivity[users[i%len(users)]] = item.LastSeenAt.UnixMilli()
	}
	// Unknown native identities must remain SQL NULL, not zero UUIDs.
	snapshot = append(snapshot, model.NodeOnlineConnection{NativeAuthID: "unknown", Count: 2, LastSeenAt: at})
	write(snapshot)
	if got := activity(); !reflect.DeepEqual(got, wantActivity) {
		t.Fatal("activity did not use each user's maximum timestamp")
	}
	if got := s.ListNodeOnlineConnections(instance.ID); len(got) != len(snapshot) {
		t.Fatalf("snapshot rows = %d, want %d", len(got), len(snapshot))
	}
	var nullID bool
	if err := s.queryRow("select connection_id is null from node_online_connections where node_instance_id=? and native_auth_id='unknown'", instance.ID).Scan(&nullID); err != nil || !nullID {
		t.Fatalf("unknown ID not NULL: %v, %v", nullID, err)
	}
	old := s.ListNodeOnlineConnections(instance.ID)
	checkRejected := func(items []model.NodeOnlineConnection) {
		t.Helper()
		if err := s.UpsertNodeOnlineConnections(instance.ID, items); err == nil {
			t.Fatal("invalid snapshot accepted")
		}
		if got := s.ListNodeOnlineConnections(instance.ID); !reflect.DeepEqual(got, old) {
			t.Fatal("rejected snapshot changed existing rows")
		}
		if got := activity(); !reflect.DeepEqual(got, wantActivity) {
			t.Fatal("rejected snapshot changed activity")
		}
	}
	foreignNode := mustCreateNode(t, s, model.NodeTypeNativeHy2, "online-foreign")
	foreign, err := s.CreateConnectionBundle(testHysteriaBundle(users[0], foreignNode.ID, "foreign"))
	if err != nil {
		t.Fatal(err)
	}
	invalid := append([]model.NodeOnlineConnection(nil), snapshot...)
	invalid[0].LastSeenAt = at.Add(24 * time.Hour)
	invalid[len(invalid)-1].ConnectionID = foreign.Connection.ID
	checkRejected(invalid)
	invalid[len(invalid)-1].ConnectionID = NewID("missing")
	checkRejected(invalid)
	invalid[len(invalid)-1] = invalid[0]
	checkRejected(invalid)
	invalid[len(invalid)-1] = model.NodeOnlineConnection{Count: 1}
	checkRejected(invalid)
	invalid[len(invalid)-1] = model.NodeOnlineConnection{NativeAuthID: "bad-count", Count: 0}
	checkRejected(invalid)
	invalid[len(invalid)-1].Count = -1
	checkRejected(invalid)

	// Fail after earlier insert chunks have executed, not merely in validation.
	trigger := `create trigger online_batch_fail before insert on node_online_connections when new.native_auth_id = 'fail-late' begin select raise(abort, 'test failure'); end`
	if s.dialect != "sqlite" {
		if _, err := s.exec(`create function online_batch_fail_fn() returns trigger language plpgsql as $$ begin if NEW.native_auth_id = 'fail-late' then raise exception 'test failure'; end if; return NEW; end $$`); err != nil {
			t.Fatal(err)
		}
		trigger = `create trigger online_batch_fail before insert on node_online_connections for each row execute function online_batch_fail_fn()`
	}
	if _, err := s.exec(trigger); err != nil {
		t.Fatal(err)
	}
	invalid[len(invalid)-1] = model.NodeOnlineConnection{NativeAuthID: "fail-late", Count: 1}
	checkRejected(invalid)
	drop := "drop trigger online_batch_fail"
	if s.dialect != "sqlite" {
		drop += " on node_online_connections"
	}
	if _, err := s.exec(drop); err != nil {
		t.Fatal(err)
	}

	// Reject the final activity chunk after earlier users have been updated.
	lastUser := users[0]
	for _, user := range users {
		if user.String() > lastUser.String() {
			lastUser = user
		}
	}
	trigger = fmt.Sprintf(`create trigger online_activity_fail before insert on user_activity when hex(new.user_id) = '%s' begin select raise(abort, 'test failure'); end`, strings.ToUpper(strings.ReplaceAll(lastUser.String(), "-", "")))
	if s.dialect != "sqlite" {
		if _, err := s.exec(fmt.Sprintf(`create function online_activity_fail_fn() returns trigger language plpgsql as $$ begin if NEW.user_id = '%s'::uuid then raise exception 'test failure'; end if; return NEW; end $$`, lastUser)); err != nil {
			t.Fatal(err)
		}
		trigger = `create trigger online_activity_fail before insert on user_activity for each row execute function online_activity_fail_fn()`
	}
	if _, err := s.exec(trigger); err != nil {
		t.Fatal(err)
	}
	invalid = append([]model.NodeOnlineConnection(nil), snapshot...)
	for i := range invalid {
		invalid[i].LastSeenAt = at.Add(24 * time.Hour)
	}
	checkRejected(invalid)
	drop = "drop trigger online_activity_fail"
	if s.dialect != "sqlite" {
		drop += " on user_activity"
	}
	if _, err := s.exec(drop); err != nil {
		t.Fatal(err)
	}

	// A retained native identity must be updated in place, never deleted.
	trigger = `create trigger online_keep_row before delete on node_online_connections when old.native_auth_id = 'native-0' begin select raise(abort, 'retained row deleted'); end`
	if s.dialect != "sqlite" {
		if _, err := s.exec(`create function online_keep_row_fn() returns trigger language plpgsql as $$ begin if OLD.native_auth_id = 'native-0' then raise exception 'retained row deleted'; end if; return OLD; end $$`); err != nil {
			t.Fatal(err)
		}
		trigger = `create trigger online_keep_row before delete on node_online_connections for each row execute function online_keep_row_fn()`
	}
	if _, err := s.exec(trigger); err != nil {
		t.Fatal(err)
	}
	write(snapshot)
	if got := s.ListNodeOnlineConnections(instance.ID); !reflect.DeepEqual(got, old) {
		t.Fatal("unchanged snapshot changed rows")
	}

	// Deleting 901 identities crosses the 899-ID delete chunk boundary.
	// Fail in the second chunk and ensure the earlier delete rolls back too.
	trigger = `create trigger online_delete_fail before delete on node_online_connections when old.native_auth_id = 'unknown' begin select raise(abort, 'late delete failure'); end`
	if s.dialect != "sqlite" {
		if _, err := s.exec(`create function online_delete_fail_fn() returns trigger language plpgsql as $$ begin if OLD.native_auth_id = 'unknown' then raise exception 'late delete failure'; end if; return OLD; end $$`); err != nil {
			t.Fatal(err)
		}
		trigger = `create trigger online_delete_fail before delete on node_online_connections for each row execute function online_delete_fail_fn()`
	}
	if _, err := s.exec(trigger); err != nil {
		t.Fatal(err)
	}
	checkRejected(snapshot[:1])
	drop = "drop trigger online_delete_fail"
	if s.dialect != "sqlite" {
		drop += " on node_online_connections"
	}
	if _, err := s.exec(drop); err != nil {
		t.Fatal(err)
	}
	write(snapshot[:1])
	if got := s.ListNodeOnlineConnections(instance.ID); len(got) != 1 || got[0].NativeAuthID != "native-0" || !got[0].FirstSeenAt.Equal(at) {
		t.Fatalf("chunked disappearance changed retained lifetime: %+v", got)
	}
	write(snapshot)

	// Older reports still replace the snapshot, but never rewind activity.
	next := []model.NodeOnlineConnection{snapshot[0], snapshot[451], snapshot[len(snapshot)-1]}
	next[0].FirstSeenAt = at.Add(time.Hour)
	next[0].LastSeenAt = at.Add(-time.Hour)
	next[0].Count = 3
	next[1].LastSeenAt = at.Add(-2 * time.Hour)
	// Distinct native IDs can refer to the same internal connection.
	next = append(next, model.NodeOnlineConnection{ConnectionID: next[0].ConnectionID, NativeAuthID: "alias", Count: 1})
	if _, err := s.exec("update node_online_connections set received_at_ms=1 where node_instance_id=?", instance.ID); err != nil {
		t.Fatal(err)
	}
	before := time.Now().UnixMilli()
	write(next)
	got := s.ListNodeOnlineConnections(instance.ID)
	if len(got) != len(next) {
		t.Fatalf("replacement retained stale rows: %d", len(got))
	}
	for _, item := range got {
		if item.NativeAuthID == next[0].NativeAuthID && (!item.FirstSeenAt.Equal(at) || !item.LastSeenAt.Equal(next[0].LastSeenAt) || item.Count != 3) {
			t.Fatalf("first_seen or fresh snapshot semantics lost: %+v", item)
		}
	}
	var minReceived, maxReceived int64
	if err := s.queryRow("select min(received_at_ms), max(received_at_ms) from node_online_connections where node_instance_id=?", instance.ID).Scan(&minReceived, &maxReceived); err != nil || minReceived < before || minReceived != maxReceived {
		t.Fatalf("receipt timestamp not refreshed consistently: %d %d %v", minReceived, maxReceived, err)
	}
	if got := activity(); !reflect.DeepEqual(got, wantActivity) {
		t.Fatal("older or zero timestamp rewound activity")
	}
	drop = "drop trigger online_keep_row"
	if s.dialect != "sqlite" {
		drop += " on node_online_connections"
	}
	if _, err := s.exec(drop); err != nil {
		t.Fatal(err)
	}
	write(nil)
	if got := s.ListNodeOnlineConnections(instance.ID); len(got) != 0 {
		t.Fatal("empty snapshot did not clear rows")
	}
	if got := activity(); !reflect.DeepEqual(got, wantActivity) {
		t.Fatal("empty snapshot cleared activity")
	}
	// Reappearing identities begin a new first_seen lifetime.
	next[0].FirstSeenAt = at.Add(2 * time.Hour)
	write(next[:1])
	if got := s.ListNodeOnlineConnections(instance.ID); len(got) != 1 || !got[0].FirstSeenAt.Equal(next[0].FirstSeenAt) {
		t.Fatalf("new lifetime did not use supplied first_seen: %+v", got)
	}
}
