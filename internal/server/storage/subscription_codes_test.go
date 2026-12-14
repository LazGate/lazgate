package store

import (
	"testing"
	"time"

	"laz/internal/common/digest"
	"laz/internal/common/security/token"
	"laz/internal/server/common/model"
	"laz/internal/server/common/subcode"
)

func TestBundleSubscriptionCodes(t *testing.T) {
	raw := openTargetSQLite(t)
	st, err := WrapSecrets(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	user := mustCreateUser(t, st, "codes")
	node := mustCreateNode(t, st, model.NodeTypeNativeHy2, "test")
	if _, err = raw.exec("update subscription_code_counter set issued=63"); err != nil {
		t.Fatal(err)
	}
	b, err := st.CreateConnectionBundle(testHysteriaBundle(user.ID, node.ID, "phone"))
	if err != nil {
		t.Fatal(err)
	}
	var count int
	if err = raw.queryRow("select count(*) from subscription_codes").Scan(&count); err != nil || count != 2 {
		t.Fatalf("missing codes before first view: %d %v", count, err)
	}
	group, err := st.ConnectionGroupToken(b.GroupID)
	if err != nil {
		t.Fatal(err)
	}
	record, err := st.ReusableConnectionSubscriptionToken(b.Connection.ID, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[token.Token]int{group: 13, record.Token: 14} {
		code, err := st.SubscriptionCode(key)
		if err != nil || len(code) != want {
			t.Fatalf("wrong length %d %v", len(code), err)
		}
		hash, err := st.SubscriptionTokenHashByCode(digest.Sum256([]byte(code)))
		if err != nil || hash != key.Hash() {
			t.Fatal("wrong code scope", err)
		}
	}
	// Simulate tokens issued before the migration and a colliding first candidate.
	if _, err = raw.exec("delete from subscription_codes where token_hash=?", record.Token.Hash()); err != nil {
		t.Fatal(err)
	}
	collision := subcode.Derive(record.Token, 66, 0)
	if _, err = raw.exec("insert into subscription_codes(token_hash,code_hash,ordinal,attempt) values(?,?,1,0)", digest.Sum256([]byte("other")), digest.Sum256([]byte(collision))); err != nil {
		t.Fatal(err)
	}
	if _, err = st.SubscriptionCode(record.Token); err == nil {
		t.Fatal("read created a missing code")
	}
	for range 2 {
		if err = st.InitializeSubscriptionCodes(); err != nil {
			t.Fatal(err)
		}
	}
	code, err := st.SubscriptionCode(record.Token)
	if err != nil || code != subcode.Derive(record.Token, 66, 1) {
		t.Fatal("collision not retried", err)
	}
	again, err := st.SubscriptionCode(record.Token)
	if err != nil || code != again {
		t.Fatal("retry not stable", err)
	}
	var issued int
	if err = raw.queryRow("select issued from subscription_code_counter").Scan(&issued); err != nil || issued != 66 {
		t.Fatal("counter advanced on read", issued, err)
	}
}

func TestSubscriptionCodeInitialization(t *testing.T) {
	raw := openTargetSQLite(t)
	st, err := WrapSecrets(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	user := mustCreateUser(t, st, "existing")
	node := mustCreateNode(t, st, model.NodeTypeNativeHy2, "existing")
	b, err := st.CreateConnectionBundle(testHysteriaBundle(user.ID, node.ID, "phone"))
	if err != nil {
		t.Fatal(err)
	}
	group, err := st.ConnectionGroupToken(b.GroupID)
	if err != nil {
		t.Fatal(err)
	}
	record, err := st.ReusableConnectionSubscriptionToken(b.Connection.ID, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = raw.exec("delete from subscription_codes"); err != nil {
		t.Fatal(err)
	}
	if _, err = raw.exec("update connection_subscription_tokens set status='deleted'"); err != nil {
		t.Fatal(err)
	}
	if err = st.InitializeSubscriptionCodes(); err != nil {
		t.Fatal(err)
	}
	if _, err = st.SubscriptionCode(group); err != nil {
		t.Fatal(err)
	}
	if _, err = st.SubscriptionCode(record.Token); err == nil {
		t.Fatal("revoked credential was issued a code")
	}
	if _, err = st.ReusableConnectionSubscriptionToken(b.Connection.ID, time.Now()); err == nil {
		t.Fatal("revoked subscription reactivated")
	}
}
